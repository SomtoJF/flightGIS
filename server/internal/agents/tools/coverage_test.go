package tools

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/model"
)

func TestLocationCoverageKeepsRouteState(t *testing.T) {
	geo := testGeoapify(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("text") {
		case "National Theatre":
			fmt.Fprint(w, collection(firstMatch))
		case "Lagos":
			fmt.Fprint(w, collection(firstMatch, secondMatch))
		default:
			t.Errorf("unexpected place lookup: %s", r.URL)
		}
	})
	state := RouteState{
		Start: RouteEndpoint{SlotID: "start", Resolved: &model.Location{LocationName: "Existing start"}},
		End:   RouteEndpoint{SlotID: "destination", RequestedLabel: "Existing destination"},
	}
	route := NewRouteTools(geo, state)
	turn := RouteTurn{
		FlightRoute: &model.FlightRoute{Status: "draft"},
		Metadata:    &model.RouteMetadata{Options: &model.RouteOptions{Preview: true}},
	}
	route.Turn = turn
	route.Zones = model.AirspaceZones{{ZoneSummary: model.ZoneSummary{Name: "Existing map zone"}}}
	for _, tc := range []struct {
		input, expected string
		hasCoverage     bool
	}{
		{`{"place":{"query":" National Theatre "}}`, `"location":"National Theatre, Lagos"`, true},
		{`{"place":{"query":"Lagos"}}`, `"choices":[`, false},
		{`{"location":{"lng":0,"lat":0}}`, `"coordinates":{"lng":0,"lat":0}`, true},
		{`{"location":{"lng":0}}`, `"error":"Provide valid coordinates."`, false},
	} {
		result, handled, err := route.Call(t.Context(), types.ToolCall{Name: coverageTool, Arguments: tc.input})
		if !handled || err != nil || !strings.Contains(result, tc.expected) {
			t.Fatalf("%s: %s (%v)", tc.input, result, err)
		}
		var reply struct {
			Coverage *model.AirspaceCoverage `json:"coverage"`
		}
		if err := json.Unmarshal([]byte(result), &reply); err != nil {
			t.Fatal(err)
		}
		if (reply.Coverage != nil) != tc.hasCoverage {
			t.Fatalf("unexpected presence of coverage: %s", result)
		}
		if coverage := reply.Coverage; coverage != nil && (coverage.Terrain == nil || coverage.Airports == nil ||
			coverage.PublishedKeepOutZones == nil || coverage.AltitudeCheck != "unchecked") {
			t.Fatalf("incomplete coverage response: %s", result)
		}
		if !reflect.DeepEqual(route.state, state) || !reflect.DeepEqual(route.Turn, turn) ||
			len(route.Zones) != 1 || route.Zones[0].Name != "Existing map zone" {
			t.Fatal("coverage changed route or map state")
		}
	}
}
