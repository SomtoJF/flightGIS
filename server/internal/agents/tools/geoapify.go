package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/somtoJF/flightGIS/internal/airspace"
	"github.com/somtoJF/flightGIS/internal/model"
)

const (
	geocodePath   = "/v1/geocode/search"
	batchPath     = "/v1/batch"
	lookupTimeout = 15 * time.Second
)

type Geoapify struct {
	key          string
	baseURL      string
	client       *http.Client
	pollInterval time.Duration
}

func NewGeoapify(key string) Geoapify {
	return Geoapify{key: key, baseURL: "https://api.geoapify.com", client: http.DefaultClient, pollInterval: time.Second}
}

type locationQuery struct {
	Query     string           `json:"query"`
	Proximity *coordinateInput `json:"proximity"`
}

type coordinateInput struct {
	Lng *float64 `json:"lng"`
	Lat *float64 `json:"lat"`
}

func (p *coordinateInput) coordinates() (model.Coordinates, bool) {
	if p == nil || p.Lng == nil || p.Lat == nil {
		return model.Coordinates{}, false
	}
	point := model.Coordinates{Lng: *p.Lng, Lat: *p.Lat}
	return point, validCoordinates(point)
}

func validCoordinates(p model.Coordinates) bool {
	return p.Lng >= -180 && p.Lng <= 180 && p.Lat >= -90 && p.Lat <= 90
}

func (q locationQuery) params() map[string]string {
	return map[string]string{"text": q.Query, "bias": q.bias(), "format": "geojson", "limit": "5"}
}

func (q locationQuery) bias() string {
	if point, ok := q.Proximity.coordinates(); ok {
		return "proximity:" + strconv.FormatFloat(point.Lng, 'f', -1, 64) + "," + strconv.FormatFloat(point.Lat, 'f', -1, 64)
	}
	return "countrycode:none"
}

type lookupResult struct {
	Location *model.Location       `json:"location,omitempty"`
	Choices  model.LocationChoices `json:"choices,omitempty"`
	Error    string                `json:"error,omitempty"`
}

func failedLookup() lookupResult {
	return lookupResult{Error: "Location lookup failed. Retry this endpoint."}
}

func (g Geoapify) resolveSingle(ctx context.Context, q locationQuery) lookupResult {
	params := url.Values{}
	for key, value := range q.params() {
		params.Set(key, value)
	}
	var result json.RawMessage
	status, err := g.request(ctx, http.MethodGet, geocodePath, params, nil, &result)
	if err != nil || status != http.StatusOK {
		return failedLookup()
	}
	return parseCandidates(result)
}

type batchInput struct {
	ID     string            `json:"id"`
	Params map[string]string `json:"params"`
}

type batchResponse struct {
	ID      string `json:"id"`
	Results []struct {
		ID     string          `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	} `json:"results"`
}

func (g Geoapify) resolveBatch(ctx context.Context, start, destination locationQuery) (lookupResult, lookupResult) {
	results := g.resolveMany(ctx, []batchInput{{"start", start.params()}, {"destination", destination.params()}})
	return results["start"], results["destination"]
}

func (g Geoapify) resolveMany(ctx context.Context, inputs []batchInput) map[string]lookupResult {
	results := make(map[string]lookupResult, len(inputs))
	for _, input := range inputs {
		results[input.ID] = failedLookup()
	}
	payload, err := json.Marshal(struct {
		API      string       `json:"api"`
		Priority int          `json:"priority"`
		Inputs   []batchInput `json:"inputs"`
	}{geocodePath, 1, inputs})
	if err != nil {
		return results
	}
	var response batchResponse
	status, err := g.request(ctx, http.MethodPost, batchPath, url.Values{}, payload, &response)
	jobID := response.ID
	for err == nil && status == http.StatusAccepted && jobID != "" {
		if err = waitForBatch(ctx, g.pollInterval); err != nil {
			break
		}
		response = batchResponse{}
		status, err = g.request(ctx, http.MethodGet, batchPath, url.Values{"id": {jobID}}, nil, &response)
	}
	if err != nil || status != http.StatusOK {
		return results
	}
	for _, item := range response.Results {
		if _, ok := results[item.ID]; ok && (len(item.Error) == 0 || string(item.Error) == "null") {
			results[item.ID] = parseCandidates(item.Result)
		}
	}
	return results
}

func waitForBatch(ctx context.Context, interval time.Duration) error {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (g Geoapify) request(ctx context.Context, method, path string, query url.Values, body []byte, target any) (int, error) {
	if g.key == "" {
		return 0, errors.New("Geoapify key unavailable")
	}
	query.Set("apiKey", g.key)
	req, err := http.NewRequestWithContext(ctx, method, g.baseURL+path+"?"+query.Encode(), bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := g.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusAccepted {
		return response.StatusCode, nil
	}
	err = json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(target)
	return response.StatusCode, err
}

func parseCandidates(raw json.RawMessage) lookupResult {
	var result struct {
		Features *[]struct {
			Properties struct {
				Lng        *float64 `json:"lon"`
				Lat        *float64 `json:"lat"`
				Formatted  string   `json:"formatted"`
				PlaceID    string   `json:"place_id"`
				Datasource struct {
					Attribution string `json:"attribution"`
				} `json:"datasource"`
			} `json:"properties"`
		} `json:"features"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Features == nil {
		return failedLookup()
	}

	var choices model.LocationChoices
	seen := map[model.Coordinates]bool{}
	for _, feature := range *result.Features {
		p := feature.Properties
		point, valid := (&coordinateInput{p.Lng, p.Lat}).coordinates()
		name := strings.TrimSpace(p.Formatted)
		if !valid || name == "" || seen[point] {
			continue
		}
		seen[point] = true
		attribution := "Geoapify"
		if p.Datasource.Attribution != "" {
			attribution += " · " + p.Datasource.Attribution
		}
		choices = append(choices, model.Location{LocationName: name, Coordinates: point, Attribution: attribution, PlaceID: p.PlaceID})
		if len(choices) == 5 {
			break
		}
	}
	switch len(choices) {
	case 0:
		if len(*result.Features) > 0 {
			return failedLookup()
		}
		return lookupResult{Error: "No matches. Ask for a more specific place name."}
	case 1:
		return lookupResult{Location: &choices[0]}
	default:
		return lookupResult{Choices: choices}
	}
}

// placeArea requests only the selected place's details feature.
func (g Geoapify) placeArea(ctx context.Context, placeID string) (json.RawMessage, string, error) {
	if placeID == "" {
		return nil, "", nil
	}
	params := url.Values{"id": {placeID}, "features": {"details"}}
	var result struct {
		Features []struct {
			Geometry   json.RawMessage `json:"geometry"`
			Properties struct {
				PlaceID     string `json:"place_id"`
				FeatureType string `json:"feature_type"`
				Datasource  struct {
					Attribution string `json:"attribution"`
				} `json:"datasource"`
			} `json:"properties"`
		} `json:"features"`
	}
	status, err := g.request(ctx, http.MethodGet, "/v2/place-details", params, nil, &result)
	if err != nil || (status != http.StatusOK && status != http.StatusNotFound) {
		return nil, "", errors.New("Place Details unavailable. Retry this avoid area.")
	}
	for _, feature := range result.Features {
		props := feature.Properties
		if props.FeatureType != "details" || (props.PlaceID != "" && props.PlaceID != placeID) {
			continue
		}
		area, err := airspace.ParseArea(feature.Geometry)
		if err == nil && len(area) > 0 {
			attribution := "Geoapify"
			if props.Datasource.Attribution != "" {
				attribution += " · " + props.Datasource.Attribution
			}
			return area, attribution, nil
		}
	}
	return nil, "", nil
}
