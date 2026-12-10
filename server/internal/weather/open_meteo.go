package weather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
)

const HourLayout = "2006-01-02T15:04"
const BatchSize = 20
const forecastModel = "gfs_seamless"

var ErrUnavailable = errors.New("weather forecast unavailable")
var fields = [...]string{"wind_speed_10m", "wind_direction_10m", "wind_speed_80m", "wind_direction_80m", "wind_speed_120m", "wind_direction_120m", "wind_gusts_10m", "precipitation", "weather_code"}

type Forecast struct {
	GridCenter model.Coordinates   `json:"gridCenter"`
	Source     model.WeatherSource `json:"source"`
	Hours      []model.WeatherHour `json:"hours"`
}

type Provider interface {
	Forecast(ctx context.Context, points []model.Coordinates, start, end time.Time) ([]Forecast, error)
}

type OpenMeteo struct {
	endpoint string
	apiKey   string
	http     *http.Client
}

func NewOpenMeteo(endpoint, apiKey string) *OpenMeteo {
	if endpoint == "" {
		endpoint = "https://api.open-meteo.com/v1/forecast"
		if apiKey != "" {
			endpoint = "https://customer-api.open-meteo.com/v1/forecast"
		}
	}
	return &OpenMeteo{endpoint: endpoint, apiKey: apiKey, http: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *OpenMeteo) Forecast(ctx context.Context, points []model.Coordinates, start, end time.Time) ([]Forecast, error) {
	if len(points) == 0 || len(points) > BatchSize || end.Before(start) || end.Sub(start) >= 7*24*time.Hour {
		return nil, ErrUnavailable
	}
	endpoint, err := url.Parse(c.endpoint)
	if err != nil {
		return nil, ErrUnavailable
	}
	q := endpoint.Query()
	var latitudes, longitudes []string
	for _, point := range points {
		latitudes = append(latitudes, strconv.FormatFloat(point.Lat, 'f', -1, 64))
		longitudes = append(longitudes, strconv.FormatFloat(point.Lng, 'f', -1, 64))
	}
	q.Set("latitude", strings.Join(latitudes, ","))
	q.Set("longitude", strings.Join(longitudes, ","))
	q.Set("models", forecastModel)
	q.Set("cell_selection", "nearest")
	q.Set("elevation", strings.TrimSuffix(strings.Repeat("nan,", len(points)), ","))
	q.Set("timezone", "GMT")
	q.Set("wind_speed_unit", "ms")
	q.Set("hourly", strings.Join(fields[:], ","))
	q.Set("start_hour", start.UTC().Format(HourLayout))
	q.Set("end_hour", end.UTC().Format(HourLayout))
	if c.apiKey != "" {
		q.Set("apikey", c.apiKey)
	}
	endpoint.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, ErrUnavailable
	}
	res, err := c.http.Do(req)
	if err != nil {
		// Request errors may contain the commercial key.
		return nil, ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w (HTTP %d)", ErrUnavailable, res.StatusCode)
	}
	var payload json.RawMessage
	if json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&payload) != nil {
		return nil, ErrUnavailable
	}
	var locations []forecastResponse
	if len(payload) > 0 && payload[0] == '{' && len(points) == 1 {
		locations = make([]forecastResponse, 1)
		err = json.Unmarshal(payload, &locations[0])
	} else {
		err = json.Unmarshal(payload, &locations)
	}
	if err != nil || len(locations) != len(points) {
		return nil, ErrUnavailable
	}
	return decodeLocations(locations, start.UTC(), end.UTC())
}

type forecastResponse struct {
	Latitude  *float64                   `json:"latitude"`
	Longitude *float64                   `json:"longitude"`
	UTCOffset int                        `json:"utc_offset_seconds"`
	Hourly    map[string]json.RawMessage `json:"hourly"`
}

func decodeLocations(locations []forecastResponse, start, end time.Time) ([]Forecast, error) {
	result := make([]Forecast, len(locations))
	source := model.WeatherSource{Provider: "Open-Meteo", Model: forecastModel, RetrievedAt: time.Now().UTC()}
	for i, location := range locations {
		if location.Latitude == nil || location.Longitude == nil || mathOutside(*location.Latitude, 90) ||
			mathOutside(*location.Longitude, 180) || location.UTCOffset != 0 {
			continue
		}
		result[i] = Forecast{
			GridCenter: model.Coordinates{Lat: *location.Latitude, Lng: *location.Longitude},
			Source:     source, Hours: location.hours(start, end),
		}
	}
	return result, nil
}

func mathOutside(value, bound float64) bool { return !Finite(value) || value < -bound || value > bound }

func (r forecastResponse) hours(start, end time.Time) []model.WeatherHour {
	var times []string
	if json.Unmarshal(r.Hourly["time"], &times) != nil {
		return nil
	}
	var values [len(fields)][]*float64
	for j, key := range fields {
		if json.Unmarshal(r.Hourly[key], &values[j]) != nil || len(values[j]) != len(times) {
			return nil
		}
	}
	var hours []model.WeatherHour
	for i, value := range times {
		at, err := time.Parse(HourLayout, value)
		if err != nil || at.Before(start) || at.After(end) || at != at.Truncate(time.Hour) {
			continue
		}
		if sample, ok := decodeHour(at, i, values); ok {
			hours = append(hours, sample)
		}
	}
	return hours
}

func decodeHour(at time.Time, i int, values [len(fields)][]*float64) (model.WeatherHour, bool) {
	var v [len(fields)]float64
	for j, series := range values {
		if series[i] == nil || !Finite(*series[i]) || *series[i] < 0 {
			return model.WeatherHour{}, false
		}
		v[j] = *series[i]
	}
	if max(v[1], v[3], v[5]) > 360 || v[8] > 99 || v[8] != float64(int(v[8])) {
		return model.WeatherHour{}, false
	}
	return model.WeatherHour{
		Hour: at, Wind10m: model.Wind{SpeedMps: v[0], FromDeg: v[1]},
		Wind80m: model.Wind{SpeedMps: v[2], FromDeg: v[3]}, Wind120m: model.Wind{SpeedMps: v[4], FromDeg: v[5]},
		Gust10mMps: v[6], PrecipitationMm: v[7], WeatherCode: int(v[8]),
	}, true
}
