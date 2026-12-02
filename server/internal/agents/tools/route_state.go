package tools

import (
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/somtoJF/flightGIS/internal/model"
)

type RouteState struct {
	Start     RouteEndpoint      `json:"start"`
	End       RouteEndpoint      `json:"destination"`
	Waypoints []RouteEndpoint    `json:"waypoints,omitempty"`
	Avoid     []RouteEndpoint    `json:"avoid,omitempty"`
	Options   model.RouteOptions `json:"options"`
}

type RouteEndpoint struct {
	SlotID         string                `json:"slotId,omitempty"`
	RequestedLabel string                `json:"requestedLabel,omitempty"`
	Resolved       *model.Location       `json:"resolved,omitempty"`
	Choices        model.LocationChoices `json:"choices,omitempty"`
	OfferID        uuid.UUID             `json:"-"`
	RadiusMeters   *float64              `json:"radiusMeters,omitempty"`
	bias           string
}

type EndpointChoiceName = model.EndpointChoiceName
type EndpointChoice = model.EndpointChoice

const (
	EndpointChoiceNameStartChoice = model.EndpointChoiceNameStartChoice
	EndpointChoiceNameEndChoice   = model.EndpointChoiceNameEndChoice
	EndpointChoiceNameAvoid       = model.EndpointChoiceNameAvoid
	EndpointChoiceNamePassThrough = model.EndpointChoiceNamePassThrough
)

type RouteTurn struct {
	EndpointChoices model.EndpointChoices
	FlightRoute     *model.FlightRoute
	Metadata        *model.RouteMetadata
}

func (s *RouteState) Apply(message model.Message) {
	if message.IsUserMessage {
		for _, answer := range message.EndpointAnswers {
			if endpoint := s.Endpoint(answer.SlotID); endpoint != nil && endpoint.OfferID == answer.MessageID {
				applyAnswer(endpoint, &answer)
			}
		}
		if message.EndpointAnswers == nil {
			applyAnswer(&s.Start, message.StartAnswer)
			applyAnswer(&s.End, message.EndAnswer)
		}
		return
	}
	if metadata := message.RouteMetadata; metadata != nil {
		if metadata.Options != nil {
			s.Options = *metadata.Options
		}
		if metadata.Updates == nil {
			applyLegacy(&s.Start, "start", metadata.Start, message.StartChoices, message.IdExternal)
			applyLegacy(&s.End, "destination", metadata.End, message.EndChoices, message.IdExternal)
			return
		}
		for _, update := range metadata.Updates {
			var choices model.LocationChoices
			for _, offer := range message.EndpointChoices {
				if offer.SlotID == update.SlotID {
					choices = offer.Choices
					break
				}
			}
			s.applyUpdate(update, choices, message.IdExternal)
		}
	}
}

func (s *RouteState) Endpoint(slotID string) *RouteEndpoint {
	switch slotID {
	case "start":
		return &s.Start
	case "destination":
		return &s.End
	}
	for _, group := range [][]RouteEndpoint{s.Waypoints, s.Avoid} {
		for i := range group {
			if group[i].SlotID == slotID {
				return &group[i]
			}
		}
	}
	return nil
}

func applyAnswer(endpoint *RouteEndpoint, answer *model.LocationAnswer) {
	if answer != nil {
		endpoint.Resolved = &answer.Location
		endpoint.Choices = nil
		endpoint.OfferID = uuid.Nil
	}
}

func applyLegacy(endpoint *RouteEndpoint, slotID string, update *model.EndpointUpdate, choices model.LocationChoices, id uuid.UUID) {
	if update != nil {
		*endpoint = RouteEndpoint{SlotID: slotID, RequestedLabel: update.Query,
			Resolved: update.Resolved, Choices: choices, OfferID: id, bias: update.Bias}
	}
}

func (s *RouteState) applyUpdate(update model.SlotUpdate, choices model.LocationChoices, id uuid.UUID) {
	endpoint := RouteEndpoint{SlotID: update.SlotID, RequestedLabel: update.Query, Resolved: update.Resolved,
		Choices: choices, OfferID: id, RadiusMeters: update.RadiusMeters, bias: update.Bias}
	switch update.Name {
	case EndpointChoiceNameStartChoice:
		s.Start = endpoint
	case EndpointChoiceNameEndChoice:
		s.End = endpoint
	case EndpointChoiceNamePassThrough:
		s.Waypoints = setSlot(s.Waypoints, endpoint, update.Removed)
	case EndpointChoiceNameAvoid:
		s.Avoid = setSlot(s.Avoid, endpoint, update.Removed)
	}
}

func setSlot(group []RouteEndpoint, endpoint RouteEndpoint, removed bool) []RouteEndpoint {
	i := slices.IndexFunc(group, func(active RouteEndpoint) bool { return active.SlotID == endpoint.SlotID })
	switch {
	case removed && i >= 0:
		return slices.Delete(group, i, i+1)
	case removed:
		return group
	case i >= 0:
		group[i] = endpoint
		return group
	default:
		group = append(group, endpoint)
		slices.SortFunc(group, func(a, b RouteEndpoint) int { return strings.Compare(a.SlotID, b.SlotID) })
		return group
	}
}
