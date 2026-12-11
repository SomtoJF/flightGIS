package tools

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/somtoJF/flightGIS/internal/aipi/types"
)

func TestAirspaceZonePlaceResolution(t *testing.T) {
	const place = `{"properties":{"lon":3.38,"lat":6.52,"formatted":"Named area, Lagos","place_id":"named"}}`
	const boundary = `{"geometry":{"type":"Polygon","coordinates":[[[3,6],[4,6],[4,7],[3,6]]]},"properties":{"feature_type":"details","place_id":"named"}}`
	geo := testGeoapify(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case geocodePath:
			switch r.URL.Query().Get("text") {
			case "Named area":
				fmt.Fprint(w, collection(place))
			case "Ambiguous":
				fmt.Fprint(w, collection(firstMatch, secondMatch))
			case "Point only":
				fmt.Fprint(w, collection(firstMatch))
			default:
				t.Errorf("unexpected lookup: %s", r.URL.Path)
				w.WriteHeader(400)
			}
		case "/v2/place-details":
			if r.URL.Query().Get("id") != "named" {
				t.Errorf("unexpected place ID: %s", r.URL.Query().Get("id"))
			}
			fmt.Fprint(w, collection(boundary))
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(400)
		}
	})

	tool := NewRouteTools(geo, RouteState{})
	for _, test := range []struct {
		name, args, clarification string
		choices                   int
	}{
		{"missing", `{}`, "place or country", 0},
		{"ambiguous", `{"place":"Ambiguous"}`, "which place", 2},
		{"boundary unavailable", `{"place":"Point only"}`, "explicit radius", 0},
		{"boundary", `{"place":"Named area"}`, "", 0},
		{"radius", `{"place":"Point only","radiusMeters":1000}`, "", 0},
		{"country", `{"place":"Nigeria"}`, "", 0},
		{"UK", `{"place":"UK"}`, "", 0},
		{"United Kingdom", `{"place":"United Kingdom"}`, "", 0},
		{"GB", `{"place":"GB"}`, "", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw, handled, err := tool.Call(t.Context(), types.ToolCall{Name: airspaceZonesTool, Arguments: test.args})
			var reply struct {
				lookupResult
				Coverage struct{ Status string }
				Count    *int
			}
			if err != nil || !handled || json.Unmarshal([]byte(raw), &reply) != nil {
				t.Fatalf("invalid tool response: %s, %v", raw, err)
			}
			if test.clarification != "" {
				if !strings.Contains(reply.Error, test.clarification) || len(reply.Choices) != test.choices {
					t.Fatalf("unexpected clarification: %s", raw)
				}
			} else if reply.Error != "" || reply.Coverage.Status != "unavailable" || reply.Count == nil || *reply.Count != 0 {
				t.Fatalf("expected unavailable catalog summary: %s", raw)
			}
		})
	}
}
