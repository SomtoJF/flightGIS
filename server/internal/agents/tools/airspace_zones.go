package tools

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/airspace"
	"github.com/somtoJF/flightGIS/internal/model"
)

const airspaceZonesTool = "GetAirspaceZones"

func airspaceZonesDefinition() types.ToolDefinition {
	return types.ToolDefinition{
		Name:        airspaceZonesTool,
		Description: "Find imported airport and heliport buffer zones intersecting a named area, independently of any route. Use Nigeria alone for an explicit countrywide request. Provide a radius only when the user specifies one.",
		Parameters: toolParameters(map[string]any{
			"place":        map[string]string{"type": "string", "description": "Place name with any regional qualifiers provided by the user."},
			"radiusMeters": map[string]any{"type": "number", "exclusiveMinimum": 0},
		}, "place"),
	}
}

func (r *RouteTools) getAirspaceZones(ctx context.Context, arguments string) any {
	var input struct {
		Place        string   `json:"place"`
		RadiusMeters *float64 `json:"radiusMeters"`
	}
	if json.Unmarshal([]byte(arguments), &input) != nil || strings.TrimSpace(input.Place) == "" {
		return lookupResult{Error: "Ask for a place or country to show zones."}
	}
	if input.RadiusMeters != nil && *input.RadiusMeters <= 0 {
		return lookupResult{Error: "Ask for a positive radius."}
	}
	place := strings.TrimSpace(input.Place)
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	area, name, attribution, unresolved := r.resolveZoneArea(ctx, place, input.RadiusMeters)
	if unresolved != nil {
		return *unresolved
	}
	zones, coverage, err := r.planner.Zones(ctx, area)
	if err != nil {
		slog.WarnContext(ctx, "airspace zones unavailable", "error", err)
	}
	r.Zones = zones
	return struct {
		Place               string                `json:"place"`
		BoundaryAttribution string                `json:"boundaryAttribution,omitempty"`
		Catalog             string                `json:"catalog"`
		Coverage            airspace.ZoneCoverage `json:"coverage"`
		Zones               []model.ZoneSummary   `json:"zones"`
		Count               int                   `json:"count"`
	}{name, attribution, "Imported airport and heliport buffers", coverage, zones.Summaries(), len(zones)}
}

func (r *RouteTools) resolveZoneArea(ctx context.Context, place string, radius *float64) (airspace.ZoneArea, string, string, *lookupResult) {
	if radius == nil && strings.EqualFold(place, "Nigeria") {
		return airspace.ZoneArea{WholeCatalog: true}, "Nigeria", "", nil
	}
	result := r.geo.resolveSingle(ctx, locationQuery{Query: place})
	if len(result.Choices) > 0 {
		result.Error = "Ask which place the user means."
	}
	if result.Location == nil {
		return airspace.ZoneArea{}, "", "", &result
	}
	location := result.Location
	if radius != nil {
		return airspace.ZoneArea{Center: location.Coordinates, RadiusMeters: *radius}, location.LocationName, location.Attribution, nil
	}
	boundary, attribution, err := r.geo.placeArea(ctx, location.PlaceID)
	if err != nil || len(boundary) == 0 {
		return airspace.ZoneArea{}, "", "", &lookupResult{Error: "No usable boundary for " + location.LocationName + ". Ask for an explicit radius."}
	}
	return airspace.ZoneArea{Boundary: boundary}, location.LocationName, attribution, nil
}
