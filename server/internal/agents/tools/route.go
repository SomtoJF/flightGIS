package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/airspace"
	"github.com/somtoJF/flightGIS/internal/model"
)

const (
	resolveLocationTool = "ResolveLocation"
	computeRouteTool    = "ComputeRoute"
	coverageTool        = "GetAirspaceCoverage"
	currentTimeTool     = "GetCurrentTime"
	maxRouteSlots       = 12
	maxRadius           = 50000
)

type RouteTools struct {
	geo     Geoapify
	planner airspace.Planner
	state   RouteState
	Turn    RouteTurn
	Zones   model.AirspaceZones
}

func NewRouteTools(geo Geoapify, state RouteState) *RouteTools {
	state.Waypoints = slices.Clone(state.Waypoints)
	state.Avoid = slices.Clone(state.Avoid)
	return &RouteTools{geo: geo, state: state}
}

func (r *RouteTools) WithPlanner(planner airspace.Planner) *RouteTools {
	r.planner = planner
	return r
}

func RouteDefinitions() []types.ToolDefinition {
	point := toolParameters(map[string]any{
		"lng": map[string]any{"type": "number", "minimum": -180, "maximum": 180},
		"lat": map[string]any{"type": "number", "minimum": -90, "maximum": 90},
	}, "lng", "lat")
	locationFields := func() map[string]any {
		return map[string]any{"query": map[string]string{"type": "string"}, "proximity": point}
	}
	location := toolParameters(locationFields(), "query")
	avoidFields := locationFields()
	avoidFields["radiusMeters"] = map[string]any{"type": "number", "exclusiveMinimum": 0, "maximum": maxRadius,
		"description": "Explicit user-provided radius as an alternative to the place boundary."}
	array := func(item any) map[string]any {
		return map[string]any{"type": "array", "items": item, "maxItems": maxRouteSlots}
	}
	altitude := map[string]any{"type": []string{"number", "null"}, "minimum": 0, "maximum": 60000}
	return append([]types.ToolDefinition{
		{
			Name:        coverageTool,
			Description: "Look up a named place or use exact coordinates to check terrain data, airport catalog and published keep-out zone coverage and freshness at one point. Read-only for the route and map.",
			Parameters:  toolParameters(map[string]any{"location": point, "place": location}),
		},
		{
			Name:        resolveLocationTool,
			Description: "When the user requests route creation or edits, resolve changed route locations together. Include waypoints and avoid areas only when requested and changed. Each supplied list replaces its group in user-requested order. An empty list clears the group. Use single matches immediately and present pending choices for approval together.",
			Parameters: toolParameters(map[string]any{"start": location, "destination": location,
				"waypoints": array(location), "avoid": array(toolParameters(avoidFields, "query"))}),
		},
		{
			Name:        computeRouteTool,
			Description: "Compute a recreational draft using the airspace catalog, resolved start and destination, and any user-requested waypoints or avoid areas. Omit unchanged options. Altitude or ceiling is feet AGL. Null altitude or ceiling restores the 400 ft default. Set preview for an explicit direct preview. Minimum terrain clearance defaults to 100 ft. With an explicit altitude AGL, weather routing needs departure with timezone, cruise airspeed and max wind speed. Automatic cruise has no weather ETA. Set weatherAware false for an airspace-only draft. Report the returned status, coverage, distance and weather result.",
			Parameters: toolParameters(map[string]any{"start": point, "end": point, "altitudeFt": altitude, "ceilingFt": altitude, "minTerrainClearanceFt": altitude,
				"extraClearanceMeters": map[string]any{"type": "number", "minimum": 0, "maximum": maxRadius},
				"profile":              map[string]string{"type": "string"}, "preview": map[string]string{"type": "boolean"},
				"weatherAware": map[string]string{"type": "boolean"}, "departureAt": weatherTimeParameter,
				"aircraftModel":     map[string]string{"type": "string", "description": "Exact drone model. A change clears saved aircraft speeds before applying any speeds supplied in this call."},
				"cruiseAirspeedMps": speedParameter, "maxWindSpeedMps": speedParameter}),
		},
		{
			Name:        currentTimeTool,
			Description: "Return the current date and time in UTC as an RFC3339 timestamp. Takes no arguments.",
			Parameters:  toolParameters(map[string]any{}, []string{}...),
		},
		airspaceZonesDefinition(),
	}, weatherDefinitions(point, location)...)
}

func (r *RouteTools) Call(ctx context.Context, call types.ToolCall) (string, bool, error) {
	var result any
	switch call.Name {
	case resolveLocationTool:
		result = r.resolve(ctx, call.Arguments)
	case computeRouteTool:
		result = r.compute(ctx, call.Arguments)
		if route, ok := result.(*model.FlightRoute); ok {
			result = summarizeRoute(route)
		}
	case forecastTool:
		result = r.getWeatherForecast(ctx, call.Arguments)
	case etaTool:
		result = calculateETA(call.Arguments)
	case coverageTool:
		result = r.coverage(ctx, call.Arguments)
	case currentTimeTool:
		result = time.Now().UTC()
	case airspaceZonesTool:
		result = r.getAirspaceZones(ctx, call.Arguments)
	default:
		return "", false, nil
	}
	data, err := json.Marshal(result)
	return string(data), true, err
}

type slotQuery struct {
	locationQuery
	RadiusMeters *float64 `json:"radiusMeters"`
}

type requestedSlot struct {
	id    string
	name  EndpointChoiceName
	query slotQuery
}

func (r *RouteTools) resolve(ctx context.Context, arguments string) any {
	var input struct {
		Start       *slotQuery  `json:"start"`
		Destination *slotQuery  `json:"destination"`
		Waypoints   []slotQuery `json:"waypoints"`
		Avoid       []slotQuery `json:"avoid"`
	}
	if json.Unmarshal([]byte(arguments), &input) != nil || (input.Start == nil && input.Destination == nil && input.Waypoints == nil && input.Avoid == nil) {
		return lookupResult{Error: "Provide at least one named route slot or replacement list."}
	}
	if len(input.Waypoints) > maxRouteSlots || len(input.Avoid) > maxRouteSlots {
		return lookupResult{Error: "Provide at most 12 waypoints and 12 avoid places."}
	}
	var slots []requestedSlot
	if input.Start != nil {
		slots = append(slots, requestedSlot{"start", EndpointChoiceNameStartChoice, *input.Start})
	}
	if input.Destination != nil {
		slots = append(slots, requestedSlot{"destination", EndpointChoiceNameEndChoice, *input.Destination})
	}
	for i, query := range input.Waypoints {
		slots = append(slots, requestedSlot{fmt.Sprintf("waypoint-%02d", i+1), EndpointChoiceNamePassThrough, query})
	}
	for i, query := range input.Avoid {
		slots = append(slots, requestedSlot{fmt.Sprintf("avoid-%02d", i+1), EndpointChoiceNameAvoid, query})
	}
	for i := range slots {
		query := &slots[i].query
		query.Query = strings.TrimSpace(query.Query)
		_, validBias := query.Proximity.coordinates()
		if query.Query == "" || (query.Proximity != nil && !validBias) ||
			(query.RadiusMeters != nil && (*query.RadiusMeters <= 0 || *query.RadiusMeters > maxRadius || slots[i].name != EndpointChoiceNameAvoid)) {
			return lookupResult{Error: "Provide a place name, valid proximity, and any explicit avoid radius between 0 and 50,000 meters."}
		}
	}

	if input.Waypoints != nil {
		r.removeTrailing(r.state.Waypoints, len(input.Waypoints), EndpointChoiceNamePassThrough)
	}
	if input.Avoid != nil {
		r.removeTrailing(r.state.Avoid, len(input.Avoid), EndpointChoiceNameAvoid)
	}
	return r.lookupSlots(ctx, slots)
}

func (r *RouteTools) removeTrailing(group []RouteEndpoint, count int, name EndpointChoiceName) {
	for i := len(group) - 1; i >= count; i-- {
		r.saveSlot(model.SlotUpdate{SlotID: group[i].SlotID, Name: name, Removed: true}, nil)
	}
}

func (r *RouteTools) lookupSlots(ctx context.Context, slots []requestedSlot) map[string]lookupResult {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	results := make(map[string]lookupResult, len(slots))
	var needsLookup []requestedSlot
	var inputs []batchInput
	for _, slot := range slots {
		endpoint := r.state.Endpoint(slot.id)
		if endpoint != nil {
			sameQuery := strings.EqualFold(slot.query.Query, endpoint.RequestedLabel) &&
				(slot.query.Proximity == nil || slot.query.bias() == endpoint.bias)
			issuedThisTurn := slices.ContainsFunc(r.Turn.EndpointChoices, func(offer EndpointChoice) bool { return offer.SlotID == slot.id })
			if (sameQuery || issuedThisTurn) && (len(endpoint.Choices) > 0 || endpoint.Resolved != nil) {
				result := lookupResult{Location: endpoint.Resolved, Choices: endpoint.Choices}
				if sameQuery && !sameNumber(slot.query.RadiusMeters, endpoint.RadiusMeters) {
					r.recordLookup(slot, result)
				}
				results[slot.id] = result
				continue
			}
		}
		needsLookup = append(needsLookup, slot)
		inputs = append(inputs, batchInput{slot.id, slot.query.params()})
	}
	var fetched map[string]lookupResult
	switch len(inputs) {
	case 0:
		return results
	case 1:
		slot := needsLookup[0]
		fetched = map[string]lookupResult{slot.id: r.geo.resolveSingle(ctx, slot.query.locationQuery)}
	default:
		fetched = r.geo.resolveMany(ctx, inputs)
	}
	for _, slot := range needsLookup {
		result := fetched[slot.id]
		r.recordLookup(slot, result)
		results[slot.id] = result
	}
	return results
}

func sameNumber(a, b *float64) bool {
	return a == b || (a != nil && b != nil && *a == *b)
}

func (r *RouteTools) recordLookup(slot requestedSlot, result lookupResult) {
	r.saveSlot(model.SlotUpdate{SlotID: slot.id, Name: slot.name, RadiusMeters: slot.query.RadiusMeters,
		EndpointUpdate: model.EndpointUpdate{Resolved: result.Location, Query: slot.query.Query, Bias: slot.query.bias()}}, result.Choices)
}

func (r *RouteTools) saveSlot(update model.SlotUpdate, choices model.LocationChoices) {
	metadata := r.metadata()
	metadata.Updates = slices.DeleteFunc(metadata.Updates, func(item model.SlotUpdate) bool { return item.SlotID == update.SlotID })
	metadata.Updates = append(metadata.Updates, update)
	r.Turn.EndpointChoices = slices.DeleteFunc(r.Turn.EndpointChoices, func(item EndpointChoice) bool { return item.SlotID == update.SlotID })
	if len(choices) > 0 {
		r.Turn.EndpointChoices = append(r.Turn.EndpointChoices, EndpointChoice{
			SlotID: update.SlotID, Name: update.Name, RequestedLabel: update.Query, Choices: choices})
	}
	r.state.applyUpdate(update, choices, uuid.Nil)
	r.Turn.FlightRoute = nil
}

func (r *RouteTools) metadata() *model.RouteMetadata {
	if r.Turn.Metadata == nil {
		r.Turn.Metadata = &model.RouteMetadata{}
	}
	return r.Turn.Metadata
}

func (r *RouteTools) compute(ctx context.Context, arguments string) any {
	var input struct {
		Start *coordinateInput `json:"start"`
		End   *coordinateInput `json:"end"`
	}
	if json.Unmarshal([]byte(arguments), &input) != nil {
		return lookupResult{Error: "Provide valid route options."}
	}
	options, err := updateOptions(r.state.Options, arguments)
	if err != nil {
		return lookupResult{Error: err.Error()}
	}
	if !equalOptions(options, r.state.Options) {
		r.state.Options = options
		r.metadata().Options = &options
		r.Turn.FlightRoute = nil
	}
	if input.Start != nil || input.End != nil {
		if !matchesEndpoint(input.Start, r.state.Start) || !matchesEndpoint(input.End, r.state.End) {
			return lookupResult{Error: "Use the exact resolved or approved start and destination coordinates."}
		}
	}
	route, err := r.routeRequest(options)
	if err != nil {
		return lookupResult{Error: err.Error()}
	}
	if missing := missingWeatherInputs(options); len(missing) > 0 && !options.Preview {
		return lookupResult{Error: "Provide " + strings.Join(missing, ", ") + ". For an airspace-only draft set weatherAware false."}
	}
	if len(route.Avoid) > 0 {
		if err := r.resolveAvoidAreas(ctx, route.Avoid); err != nil {
			return lookupResult{Error: err.Error()}
		}
	}
	result, err := r.planner.Compute(ctx, route)
	if err != nil {
		if result == nil {
			return lookupResult{Error: err.Error()}
		}
		slog.WarnContext(ctx, "airspace route checks unavailable", "error", err)
	}
	r.Turn.FlightRoute = result
	return result
}

func matchesEndpoint(input *coordinateInput, endpoint RouteEndpoint) bool {
	point, ok := input.coordinates()
	return ok && endpoint.Resolved != nil && endpoint.Resolved.Coordinates == point
}

func (r *RouteTools) routeRequest(options model.RouteOptions) (airspace.Request, error) {
	request := airspace.Request{Options: options}
	endpoints := []RouteEndpoint{r.state.Start}
	endpoints = append(endpoints, r.state.Waypoints...)
	endpoints = append(endpoints, r.state.End)
	for _, endpoint := range endpoints {
		if endpoint.Resolved == nil {
			return request, errors.New("Resolve the start, any requested waypoints and the destination. Ask the user to approve pending choices together.")
		}
		request.Points = append(request.Points, airspace.RequiredPoint{Name: endpoint.Resolved.LocationName, Coordinates: endpoint.Resolved.Coordinates})
	}
	if !slices.ContainsFunc(request.Points, func(p airspace.RequiredPoint) bool {
		return p.Coordinates != request.Points[0].Coordinates
	}) {
		return request, errors.New("Route must include at least two distinct points.")
	}
	if options.Preview || (options.Profile != "" && options.Profile != "recreational") {
		return request, nil
	}
	for _, endpoint := range r.state.Avoid {
		if endpoint.Resolved == nil {
			if len(endpoint.Choices) > 0 {
				return request, fmt.Errorf("The requested avoid area %q has pending choices. Ask the user to approve pending choices together.", endpoint.RequestedLabel)
			}
			return request, fmt.Errorf("Resolve the requested avoid area %q before computing a draft.", endpoint.RequestedLabel)
		}
		request.Avoid = append(request.Avoid, airspace.AvoidArea{ID: endpoint.SlotID, Location: *endpoint.Resolved, RadiusMeters: endpoint.RadiusMeters})
	}
	return request, nil
}

func (r *RouteTools) resolveAvoidAreas(ctx context.Context, areas []airspace.AvoidArea) error {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	for i := range areas {
		area := &areas[i]
		if area.RadiusMeters != nil {
			continue
		}
		geometry, attribution, err := r.geo.placeArea(ctx, area.Location.PlaceID)
		if err != nil {
			return err
		}
		if len(geometry) == 0 {
			return &airspace.AvoidError{Name: area.Location.LocationName}
		}
		area.Geometry = geometry
		if attribution != "Geoapify" {
			area.Location.Attribution = attribution
		}
	}
	return nil
}

func summarizeRoute(route *model.FlightRoute) any {
	names := make([]string, 0, len(route.KeepOutZones))
	for _, zone := range route.KeepOutZones {
		if zone.DirectBlocker {
			names = append(names, zone.Name)
		}
	}
	result := map[string]any{"label": route.Label, "status": route.Status, "detail": route.Detail,
		"distanceMeters": route.DistanceMeters, "coverage": route.Coverage,
		"directBlockers": names, "keepOutZoneCount": len(route.KeepOutZones)}
	if terrain := route.Terrain; terrain != nil {
		result["terrain"] = map[string]any{"status": terrain.Status, "coverage": terrain.Coverage, "detail": terrain.Detail,
			"mode": terrain.Mode, "cruiseElevationFt": terrain.CruiseElevationFt,
			"heightAboveTakeoffFt": terrain.HeightAboveTakeoffFt, "tightestClearanceFt": terrain.TightestClearanceFt,
			"climbPerformance": terrain.ClimbPerformance}
	}
	if route.Obstacles != nil {
		result["obstacles"] = route.Obstacles
	}
	if len(route.DetourReasons) > 0 {
		result["detourReasons"] = route.DetourReasons
	}
	if w := route.Weather; w != nil {
		summary := map[string]any{"status": w.Status, "detail": w.Detail, "retryPrompt": w.RetryPrompt,
			"arrivalAt": w.ArrivalAt, "durationSeconds": w.DurationSeconds,
			"warnings": w.Warnings, "detoured": w.Detoured, "windHeightMeters": w.WindHeightMeters,
			"heightClamped": w.HeightClamped, "checkedHours": w.CheckedHours}
		if !w.DepartureAt.IsZero() {
			summary["departureAt"] = w.DepartureAt
		}
		if len(w.Cells) > 0 {
			summary["source"] = w.Cells[0].Source
		}
		result["weather"] = summary
	}
	return result
}

func (r *RouteTools) coverage(ctx context.Context, arguments string) any {
	var input struct {
		Location *coordinateInput `json:"location"`
		Place    *locationQuery   `json:"place"`
	}
	if json.Unmarshal([]byte(arguments), &input) != nil || (input.Place == nil) == (input.Location == nil) {
		return lookupResult{Error: "Provide one named place or coordinate pair."}
	}
	point, ok := input.Location.coordinates()
	name := ""
	if input.Place != nil {
		input.Place.Query = strings.TrimSpace(input.Place.Query)
		_, validBias := input.Place.Proximity.coordinates()
		if input.Place.Query == "" || (input.Place.Proximity != nil && !validBias) {
			return lookupResult{Error: "Provide a place name and valid proximity if supplied."}
		}
		lookupCtx, cancel := context.WithTimeout(ctx, lookupTimeout)
		defer cancel()
		result := r.geo.resolveSingle(lookupCtx, *input.Place)
		if result.Location == nil {
			return result
		}
		point, ok = result.Location.Coordinates, true
		name = result.Location.LocationName
	}
	if !ok {
		return lookupResult{Error: "Provide valid coordinates."}
	}
	coverage, err := r.planner.Coverage(ctx, point)
	if err != nil {
		slog.WarnContext(ctx, "point coverage check failed", "error", err)
	}
	return map[string]any{"location": name, "coordinates": point, "coverage": coverage}
}
