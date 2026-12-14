package tools

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/airspace"
	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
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

func TestFiveCountryPointAndMapCoverage(t *testing.T) {
	dsn := os.Getenv("FIVE_CATALOG_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("FIVE_CATALOG_TEST_DATABASE_URL with the five-country release is required")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	type place struct {
		name, restrictions string
		lng, lat           float64
	}
	places := []place{
		{"Odenplan, Stockholm, Sweden", "partial", 18.0498, 59.3423},
		{"Washington, DC, United States", "partial", -77.0365, 38.8977},
		{"Kigali, Rwanda", "unavailable", 30.0588, -1.9441},
		{"Abidjan, Côte d’Ivoire", "unavailable", -4.0273, 5.3453},
		{"Pretoria, South Africa", "unavailable", 28.1881, -25.7479},
	}
	geo := testGeoapify(t, func(w http.ResponseWriter, r *http.Request) {
		for _, place := range places {
			if r.URL.Query().Get("text") == place.name {
				fmt.Fprint(w, collection(fmt.Sprintf(`{"properties":{"lon":%f,"lat":%f,"formatted":%q}}`, place.lng, place.lat, place.name)))
				return
			}
		}
		t.Errorf("unexpected geocoding query %q", r.URL.Query().Get("text"))
	})
	route := NewRouteTools(geo, RouteState{}).WithPlanner(airspace.Planner{DB: db})
	for _, place := range places {
		t.Run(place.name, func(t *testing.T) {
			for _, arguments := range []string{
				fmt.Sprintf(`{"place":{"query":%q}}`, place.name),
				fmt.Sprintf(`{"location":{"lng":%f,"lat":%f}}`, place.lng, place.lat),
			} {
				raw, handled, err := route.Call(t.Context(), types.ToolCall{Name: coverageTool, Arguments: arguments})
				var reply struct{ Coverage model.AirspaceCoverage }
				if err != nil || !handled || json.Unmarshal([]byte(raw), &reply) != nil ||
					reply.Coverage.Airports == nil || reply.Coverage.Airports.Status != "covered" ||
					reply.Coverage.Airports.Source != "OurAirports" || reply.Coverage.Airports.FreshUntil == nil ||
					reply.Coverage.PublishedKeepOutZones == nil || reply.Coverage.PublishedKeepOutZones.Status != place.restrictions {
					t.Fatalf("coverage: %s, %v", raw, err)
				}
			}
		})
	}
	gap, err := (airspace.Planner{DB: db}).Coverage(t.Context(), model.Coordinates{Lng: 18.0686, Lat: 59.3293})
	if err != nil || gap.Airports.Status != "unavailable" || gap.PublishedKeepOutZones.Status != "unavailable" {
		t.Fatalf("expected a footprint gap in central Stockholm: %+v, %v", gap, err)
	}

	var count int
	if err := db.Raw(`SELECT sum(zone_count) FROM airspace_dataset_coverage
		WHERE country='US' AND dataset_type='published_restrictions' AND deleted_at IS NULL`).Row().Scan(&count); err != nil {
		t.Fatal(err)
	}
	raw, handled, err := route.Call(t.Context(), types.ToolCall{Name: airspaceZonesTool, Arguments: `{"place":"United States"}`})
	if err != nil || !handled || !strings.Contains(raw, "Special Use Airspace") ||
		!strings.Contains(raw, "Full-Time National Security") || len(route.Zones) != count {
		t.Fatalf("US map: %d/%d zones, response %s, error %v", len(route.Zones), count, raw, err)
	}
	data, err := json.Marshal(route.Zones)
	if err != nil || len(data) >= 3_000_000 {
		t.Fatalf("US countrywide map payload: %d bytes, %v", len(data), err)
	}
	t.Logf("US countrywide map: %d zones, %d bytes", count, len(data))
}
