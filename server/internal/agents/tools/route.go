package tools

import (
	"context"
	"encoding/json"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/model"
)

const (
	resolveLocationTool = "ResolveLocation"
	computeRouteTool    = "ComputeRoute"
	directPreviewLabel  = "Direct preview · airspace and weather unchecked."
)

type RouteState struct {
	Start RouteEndpoint `json:"start"`
	End   RouteEndpoint `json:"destination"`
}

type RouteEndpoint struct {
	Resolved *model.Location       `json:"resolved,omitempty"`
	Choices  model.LocationChoices `json:"choices,omitempty"`
	OfferID  uuid.UUID             `json:"-"`
	query    string
	bias     string
}

type RouteTurn struct {
	StartChoices model.LocationChoices
	EndChoices   model.LocationChoices
	FlightRoute  *model.FlightRoute
	Metadata     *model.RouteMetadata
}

type RouteTools struct {
	geo   Geoapify
	state RouteState
	Turn  RouteTurn
}

func NewRouteTools(geo Geoapify, state RouteState) *RouteTools {
	return &RouteTools{geo: geo, state: state}
}

func RouteDefinitions() []types.ToolDefinition {
	point := toolParameters(map[string]any{
		"lng": map[string]any{"type": "number", "minimum": -180, "maximum": 180},
		"lat": map[string]any{"type": "number", "minimum": -90, "maximum": 90},
	}, "lng", "lat")
	location := toolParameters(map[string]any{
		"query":     map[string]string{"type": "string"},
		"proximity": point,
	}, "query")
	return []types.ToolDefinition{
		{
			Name:        resolveLocationTool,
			Description: "Look up named start and/or destination points. Supply both in one call when both need lookup. Supply proximity when you know the relevant area. Always ask for user approval when an endpoint has multiple distinct matches. For no matches, ask for a more specific place name. On lookup failure, identify which endpoint needs retrying and retain the successful result.",
			Parameters:  toolParameters(map[string]any{"start": location, "destination": location}),
		},
		{
			Name:        computeRouteTool,
			Description: "Compute a direct preview from the exact server-resolved or approved start and end coordinates. Both endpoints must be ready. Report the returned preview label and distance.",
			Parameters:  toolParameters(map[string]any{"start": point, "end": point}, "start", "end"),
		},
	}
}

func (r *RouteTools) Call(ctx context.Context, call types.ToolCall) (string, bool, error) {
	var result any
	switch call.Name {
	case resolveLocationTool:
		result = r.resolve(ctx, call.Arguments)
	case computeRouteTool:
		result = r.compute(call.Arguments)
	default:
		return "", false, nil
	}
	data, err := json.Marshal(result)
	return string(data), true, err
}

func (r *RouteTools) resolve(ctx context.Context, arguments string) any {
	var input struct {
		Start       *locationQuery `json:"start"`
		Destination *locationQuery `json:"destination"`
	}
	if json.Unmarshal([]byte(arguments), &input) != nil || (input.Start == nil && input.Destination == nil) {
		return lookupResult{Error: "Provide a start or destination query."}
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	results := make(map[string]lookupResult, 2)
	var startUpdate, endUpdate *model.EndpointUpdate
	if r.Turn.Metadata != nil {
		startUpdate, endUpdate = r.Turn.Metadata.Start, r.Turn.Metadata.End
	}
	start := lookupNeeded(input.Start, r.state.Start, startUpdate, results, "start")
	end := lookupNeeded(input.Destination, r.state.End, endUpdate, results, "destination")
	switch {
	case start && end:
		startResult, endResult := r.geo.resolveBatch(ctx, *input.Start, *input.Destination)
		r.recordLookup("start", *input.Start, startResult, results)
		r.recordLookup("destination", *input.Destination, endResult, results)
	case start:
		r.recordLookup("start", *input.Start, r.geo.resolveSingle(ctx, *input.Start), results)
	case end:
		r.recordLookup("destination", *input.Destination, r.geo.resolveSingle(ctx, *input.Destination), results)
	}
	return results
}

func lookupNeeded(input *locationQuery, endpoint RouteEndpoint, update *model.EndpointUpdate, results map[string]lookupResult, role string) bool {
	if input == nil {
		return false
	}
	input.Query = strings.TrimSpace(input.Query)
	_, validBias := input.Proximity.coordinates()
	if input.Query == "" || (input.Proximity != nil && !validBias) {
		results[role] = lookupResult{Error: "Provide a place name and valid optional proximity coordinates."}
		return false
	}
	// A pending choice remains authoritative for repeated queries and throughout its offer turn.
	sameQuery := strings.EqualFold(input.Query, endpoint.query) && input.bias() == endpoint.bias
	if (len(endpoint.Choices) > 0 && (update != nil || sameQuery)) || (endpoint.Resolved != nil && sameQuery) {
		results[role] = lookupResult{Location: endpoint.Resolved, Choices: endpoint.Choices}
		return false
	}
	return true
}

func (r *RouteTools) recordLookup(role string, query locationQuery, result lookupResult, results map[string]lookupResult) {
	results[role] = result
	if r.Turn.Metadata == nil {
		r.Turn.Metadata = &model.RouteMetadata{}
	}
	update := &model.EndpointUpdate{Resolved: result.Location, Query: query.Query, Bias: query.bias()}
	endpoint := RouteEndpoint{Resolved: result.Location, Choices: result.Choices, query: update.Query, bias: update.Bias}
	r.Turn.FlightRoute = nil
	if role == "start" {
		r.Turn.Metadata.Start = update
		r.Turn.StartChoices = result.Choices
		r.state.Start = endpoint
	} else {
		r.Turn.Metadata.End = update
		r.Turn.EndChoices = result.Choices
		r.state.End = endpoint
	}
}

func (r *RouteTools) compute(arguments string) any {
	var input struct {
		Start *coordinateInput `json:"start"`
		End   *coordinateInput `json:"end"`
	}
	if json.Unmarshal([]byte(arguments), &input) != nil {
		return lookupResult{Error: "Provide valid start and end coordinates."}
	}
	start, startOK := input.Start.coordinates()
	end, endOK := input.End.coordinates()
	if !startOK || !endOK {
		return lookupResult{Error: "Provide valid start and end coordinates."}
	}
	if !matchesEndpoint(start, r.state.Start) || !matchesEndpoint(end, r.state.End) {
		return lookupResult{Error: "Use the exact resolved or approved coordinates for both endpoints. Ask for approval for any pending choices."}
	}
	distance := distanceMeters(start, end)
	if start == end || distance < 1e-8 {
		return lookupResult{Error: "Start and destination must be different points."}
	}
	r.Turn.FlightRoute = &model.FlightRoute{
		Label:          directPreviewLabel,
		DistanceMeters: distance,
		Geometry:       model.RouteLine{Type: "LineString", Coordinates: [2][2]float64{{start.Lng, start.Lat}, {end.Lng, end.Lat}}},
	}
	return r.Turn.FlightRoute
}

func matchesEndpoint(point model.Coordinates, endpoint RouteEndpoint) bool {
	return len(endpoint.Choices) == 0 && endpoint.Resolved != nil && endpoint.Resolved.Coordinates == point
}

func distanceMeters(start, end model.Coordinates) float64 {
	const radians = math.Pi / 180
	const earthRadius = 6371008.8
	lat, endLat := start.Lat*radians, end.Lat*radians
	dLat := math.Sin((endLat - lat) / 2)
	dLng := math.Sin((end.Lng - start.Lng) * radians / 2)
	a := dLat*dLat + math.Cos(lat)*math.Cos(endLat)*dLng*dLng
	return 2 * earthRadius * math.Asin(math.Sqrt(min(1, a)))
}

func (s *RouteState) Apply(message model.Message) {
	if message.IsUserMessage {
		applyAnswer(&s.Start, message.StartAnswer)
		applyAnswer(&s.End, message.EndAnswer)
		return
	}
	if metadata := message.RouteMetadata; metadata != nil {
		applyUpdate(&s.Start, metadata.Start, message.StartChoices, message.IdExternal)
		applyUpdate(&s.End, metadata.End, message.EndChoices, message.IdExternal)
	}
}

func applyAnswer(endpoint *RouteEndpoint, answer *model.LocationAnswer) {
	if answer != nil {
		*endpoint = RouteEndpoint{Resolved: &answer.Location, query: endpoint.query, bias: endpoint.bias}
	}
}

func applyUpdate(endpoint *RouteEndpoint, update *model.EndpointUpdate, choices model.LocationChoices, id uuid.UUID) {
	if update != nil {
		*endpoint = RouteEndpoint{Resolved: update.Resolved, Choices: choices, OfferID: id, query: update.Query, bias: update.Bias}
	}
}
