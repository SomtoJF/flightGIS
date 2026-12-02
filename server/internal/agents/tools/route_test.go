package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/somtoJF/flightGIS/internal/airspace"
	"github.com/somtoJF/flightGIS/internal/model"
)

const firstMatch = `{"properties":{"lon":3.38,"lat":6.52,"formatted":"National Theatre, Lagos","datasource":{"attribution":"© OpenStreetMap contributors"}}}`
const secondMatch = `{"properties":{"lon":3.40,"lat":6.45,"formatted":"Freedom Park, Lagos"}}`

func collection(features ...string) string {
	return `{"type":"FeatureCollection","features":[` + strings.Join(features, ",") + `]}`
}

func testGeoapify(t *testing.T, handler http.HandlerFunc) Geoapify {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return Geoapify{key: "test-key", baseURL: server.URL, client: server.Client(), pollInterval: time.Millisecond}
}

func TestResolveSingle(t *testing.T) {
	geo := testGeoapify(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != geocodePath || q.Get("apiKey") != "test-key" || q.Get("bias") != "countrycode:none" {
			t.Errorf("unexpected single request: %s %s", r.Method, r.URL)
		}
		switch q.Get("text") {
		case "National Theatre":
			fmt.Fprint(w, collection(firstMatch, firstMatch))
		case "no matches":
			fmt.Fprint(w, collection())
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	for _, tc := range []struct {
		query, name, failure string
	}{
		{query: "National Theatre", name: "National Theatre, Lagos"},
		{query: "no matches", failure: "No matches"},
		{query: "provider failed", failure: "Location lookup failed"},
	} {
		result := geo.resolveSingle(t.Context(), locationQuery{Query: tc.query})
		if tc.failure != "" {
			if !strings.HasPrefix(result.Error, tc.failure) {
				t.Fatalf("%s: %+v", tc.query, result)
			}
			continue
		}
		if result.Location == nil || result.Location.LocationName != tc.name ||
			!strings.Contains(result.Location.Attribution, "OpenStreetMap") {
			t.Fatalf("unexpected match: %+v", result)
		}
	}
}

func TestResolveBatch(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprintf("partial=%t", partial), func(t *testing.T) {
			var polls atomic.Int32
			geo := testGeoapify(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != batchPath || r.URL.Query().Get("apiKey") != "test-key" {
					t.Errorf("unexpected batch request: %s", r.URL)
				}
				if r.Method == http.MethodPost {
					var body struct {
						API    string       `json:"api"`
						Inputs []batchInput `json:"inputs"`
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.API != geocodePath ||
						len(body.Inputs) != 2 || body.Inputs[0].ID != "start" || body.Inputs[1].ID != "destination" ||
						body.Inputs[0].Params["bias"] != "proximity:3.38,6.52" || body.Inputs[1].Params["bias"] != "proximity:3.4,6.45" ||
						body.Inputs[0].Params["text"] != "Theatre" || body.Inputs[1].Params["text"] != "Park" {
						t.Errorf("unexpected batch body: %+v, error %v", body, err)
					}
					w.WriteHeader(http.StatusAccepted)
					fmt.Fprint(w, `{"id":"job"}`)
					return
				}
				if r.Method != http.MethodGet || r.URL.Query().Get("id") != "job" {
					t.Errorf("unexpected poll: %s %s", r.Method, r.URL)
				}
				if polls.Add(1) == 1 {
					w.WriteHeader(http.StatusAccepted)
					fmt.Fprint(w, `{"status":"pending"}`)
					return
				}
				destination := `"result":` + collection(secondMatch)
				if partial {
					destination = `"error":{"message":"unavailable"}`
				}
				fmt.Fprintf(w, `{"results":[{"id":"destination",%s},{"id":"start","result":%s}]}`, destination, collection(firstMatch, secondMatch))
			})
			route := NewRouteTools(geo, RouteState{})
			result := route.resolve(t.Context(), `{"start":{"query":"Theatre","proximity":{"lng":3.38,"lat":6.52}},"destination":{"query":"Park","proximity":{"lng":3.4,"lat":6.45}}}`).(map[string]lookupResult)
			if len(result["start"].Choices) != 2 || polls.Load() != 2 {
				t.Fatalf("unexpected start or poll count: %+v", result)
			}
			end := result["destination"]
			if partial && end.Error != failedLookup().Error || !partial && (end.Location == nil || end.Location.LocationName != "Freedom Park, Lagos") {
				t.Fatalf("unexpected destination: %+v", end)
			}
		})
	}
}

func TestBatchStopsPolling(t *testing.T) {
	for _, tc := range []string{"deadline", "canceled", "failure", "completed"} {
		t.Run(tc, func(t *testing.T) {
			var polls atomic.Int32
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			geo := testGeoapify(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					polls.Add(1)
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				switch tc {
				case "completed":
					fmt.Fprintf(w, `{"results":[{"id":"start","result":%s},{"id":"destination","result":%s}]}`, collection(firstMatch), collection(secondMatch))
				default:
					w.WriteHeader(http.StatusAccepted)
					fmt.Fprint(w, `{"id":"job"}`)
					if tc == "canceled" {
						cancel()
					}
				}
			})
			if tc == "deadline" {
				geo.pollInterval = time.Minute
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, 50*time.Millisecond)
				defer stop()
			}
			start, end := geo.resolveBatch(ctx, locationQuery{Query: "Theatre"}, locationQuery{Query: "Park"})
			if tc == "completed" {
				if start.Location == nil || end.Location == nil || polls.Load() != 0 {
					t.Fatal("completed submission was polled or results were lost")
				}
				return
			}
			wantPolls := int32(0)
			if tc == "failure" {
				wantPolls = 1
			}
			if start.Error == "" || end.Error == "" || polls.Load() != wantPolls {
				t.Fatalf("failed job results: %+v %+v (%d polls)", start, end, polls.Load())
			}
		})
	}
}

func TestComputeRouteRequiresApproval(t *testing.T) {
	geo := testGeoapify(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, collection(firstMatch, secondMatch))
	})
	park := model.Location{Coordinates: model.Coordinates{Lng: 3.4, Lat: 6.45}}
	route := NewRouteTools(geo, RouteState{End: RouteEndpoint{Resolved: &park}})
	route.resolve(t.Context(), `{"start":{"query":"Theatre"}}`)
	const points = `{"start":{"lng":3.38,"lat":6.52},"end":{"lng":3.4,"lat":6.45}}`
	for _, query := range []string{"Theatre", "National Theatre, Lagos"} {
		route.resolve(t.Context(), fmt.Sprintf(`{"start":{"query":%q}}`, query))
		if result, ok := route.compute(t.Context(), points).(lookupResult); !ok || result.Error == "" || route.Turn.FlightRoute != nil {
			t.Fatalf("ambiguous endpoint accepted: %+v", result)
		}
	}
	route.state.Apply(model.Message{IsUserMessage: true, StartAnswer: &model.LocationAnswer{Location: route.Turn.EndpointChoices[0].Choices[0]}})
	result, ok := route.compute(t.Context(), points).(*model.FlightRoute)
	if !ok || result.Status != "preview" || result.Geometry.Type != "LineString" ||
		result.DistanceMeters < 8000 || result.DistanceMeters > 8200 {
		t.Fatalf("unexpected preview: %+v", result)
	}
	for _, args := range []string{
		`{"start":{"lat":6.52},"end":{"lng":3.4,"lat":6.45}}`,
		`{"start":{"lng":3.38,"lat":91},"end":{"lng":3.4,"lat":6.45}}`,
		`{"start":{"lng":3.39,"lat":6.52},"end":{"lng":3.4,"lat":6.45}}`,
	} {
		if _, ok := route.compute(t.Context(), args).(lookupResult); !ok {
			t.Fatalf("accepted invalid or mismatched coordinates: %s", args)
		}
	}
	route.state.Start.Resolved = &park
	if _, ok := route.compute(t.Context(), `{"start":{"lng":3.4,"lat":6.45},"end":{"lng":3.4,"lat":6.45}}`).(lookupResult); !ok {
		t.Fatal("accepted identical endpoints")
	}
}

func TestOrderedSlotsAndExactAvoidBoundary(t *testing.T) {
	const approvedID = "exact-park-id"
	const square = `{"type":"Polygon","coordinates":[[[3.3,6.4],[3.5,6.4],[3.5,6.6],[3.3,6.6],[3.3,6.4]]]}`
	const parkChoice = `{"properties":{"lon":3.4,"lat":6.45,"formatted":"Selected park","place_id":"exact-park-id"}}`
	var details atomic.Int32
	geo := testGeoapify(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case batchPath:
			var request struct{ Inputs []batchInput }
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
				return
			}
			if len(request.Inputs) != 3 || request.Inputs[0].ID != "waypoint-01" ||
				request.Inputs[1].ID != "waypoint-02" || request.Inputs[2].ID != "avoid-01" {
				t.Errorf("unexpected route slots: %+v", request.Inputs)
			}
			fmt.Fprintf(w, `{"results":[{"id":"waypoint-02","result":%s},{"id":"avoid-01","result":%s},{"id":"waypoint-01","result":%s}]}`,
				collection(secondMatch, firstMatch), collection(parkChoice), collection(firstMatch, secondMatch))
		case "/v2/place-details":
			if r.URL.Query().Get("id") != approvedID || r.URL.Query().Get("features") != "details" {
				t.Errorf("unexpected place details lookup: %s", r.URL)
			}
			details.Add(1)
			fmt.Fprint(w, collection(
				`{"properties":{"place_id":"other","feature_type":"details"},"geometry":`+square+`}`,
				`{"properties":{"place_id":"exact-park-id","feature_type":"details","datasource":{"attribution":"© OpenStreetMap"}},"geometry":`+square+`}`))
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	route := NewRouteTools(geo, RouteState{})
	route.resolve(t.Context(), `{"waypoints":[{"query":"First"},{"query":"Second"}],"avoid":[{"query":"Park"}]}`)
	if len(route.Turn.EndpointChoices) != 3 || route.Turn.EndpointChoices[2].Choices[0].PlaceID != approvedID || details.Load() != 0 {
		t.Fatalf("unexpected offers: %+v", route.Turn.EndpointChoices)
	}

	offer := model.Message{IdExternal: uuid.New(), EndpointChoices: route.Turn.EndpointChoices, RouteMetadata: route.Turn.Metadata}
	var state RouteState
	state.Apply(offer)
	for _, index := range []int{1, 0, 2} {
		choice := offer.EndpointChoices[index]
		state.Apply(model.Message{IsUserMessage: true, EndpointAnswers: model.EndpointAnswers{
			{SlotID: choice.SlotID, MessageID: offer.IdExternal, Location: choice.Choices[0]},
		}})
	}
	if state.Waypoints[0].Resolved.LocationName != "National Theatre, Lagos" || state.Waypoints[1].Resolved.LocationName != "Freedom Park, Lagos" {
		t.Fatalf("approvals changed waypoint order: %+v", state.Waypoints)
	}
	areas := []airspace.AvoidArea{{Location: *state.Avoid[0].Resolved}}
	if err := route.resolveAvoidAreas(t.Context(), areas); err != nil || details.Load() != 1 ||
		len(areas[0].Geometry) == 0 || !strings.Contains(areas[0].Location.Attribution, "OpenStreetMap") {
		t.Fatalf("approved geometry was not loaded: %+v, %v", areas, err)
	}
}
