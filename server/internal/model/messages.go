package model

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Message struct {
	ID            uint      `gorm:"primaryKey;autoIncrement" json:"-"`
	IdExternal    uuid.UUID `gorm:"type:uuid;not null;unique;default:gen_random_uuid()" json:"id"`
	ChatID        uint      `gorm:"not null;index" json:"-"`
	Chat          Chat      `gorm:"foreignKey:ChatID;constraint:OnDelete:CASCADE" json:"-"`
	IsUserMessage bool      `gorm:"not null" json:"isUserMessage"`
	// The idx_messages_text_search index covers to_tsvector('english', message_text).
	EndpointChoices EndpointChoices `gorm:"type:jsonb" json:"endpointChoices,omitempty"`
	EndpointAnswers EndpointAnswers `gorm:"type:jsonb" json:"endpointAnswers,omitempty"`
	MessageText     string          `gorm:"not null" json:"messageText"`
	Suggestions     []string        `gorm:"-" json:"suggestions,omitempty"`
	StartChoices    LocationChoices `gorm:"type:jsonb" json:"startChoices"`
	EndChoices      LocationChoices `gorm:"type:jsonb" json:"endChoices"`
	StartAnswer     *LocationAnswer `gorm:"type:jsonb" json:"startAnswer"`
	EndAnswer       *LocationAnswer `gorm:"type:jsonb" json:"endAnswer"`
	FlightRoute     *FlightRoute    `gorm:"type:jsonb" json:"flightRoute"`
	Zones           AirspaceZones   `gorm:"type:jsonb" json:"zones,omitzero"`
	RouteMetadata   *RouteMetadata  `gorm:"type:jsonb" json:"-"`
	CreatedAt       time.Time       `json:"createdAt"`
	UpdatedAt       time.Time       `json:"-"`
	DeletedAt       gorm.DeletedAt  `json:"-"`
}

// MarshalJSON projects endpoint changes for map replay while keeping metadata internal.
func (m Message) MarshalJSON() ([]byte, error) {
	type fields Message
	wire := struct {
		fields
		StartUpdate        *publicEndpointUpdate  `json:"startUpdate,omitempty"`
		EndUpdate          *publicEndpointUpdate  `json:"endUpdate,omitempty"`
		EndpointUpdates    []PublicEndpointUpdate `json:"endpointUpdates,omitempty"`
		RouteInputsChanged bool                   `json:"routeInputsChanged,omitempty"`
	}{fields: fields(m)}
	if m.RouteMetadata != nil {
		wire.StartUpdate = visibleEndpointUpdate(m.RouteMetadata.Start)
		wire.EndUpdate = visibleEndpointUpdate(m.RouteMetadata.End)
		for _, update := range m.RouteMetadata.Updates {
			wire.EndpointUpdates = append(wire.EndpointUpdates, PublicEndpointUpdate{update.SlotID, update.Name, update.Resolved, update.Removed})
		}
		wire.RouteInputsChanged = m.RouteMetadata.Options != nil
	}
	return json.Marshal(wire)
}

type publicEndpointUpdate struct {
	Resolved *Location `json:"resolved"`
}

func visibleEndpointUpdate(update *EndpointUpdate) *publicEndpointUpdate {
	if update == nil {
		return nil
	}
	return &publicEndpointUpdate{Resolved: update.Resolved}
}

type Coordinates struct {
	Lng float64 `json:"lng"`
	Lat float64 `json:"lat"`
}

type Location struct {
	LocationName string      `json:"locationName"`
	Coordinates  Coordinates `json:"coordinates"`
	Attribution  string      `json:"attribution"`
	PlaceID      string      `json:"placeId,omitempty"`
}

type LocationChoices []Location

type EndpointChoiceName string

const (
	EndpointChoiceNameStartChoice EndpointChoiceName = "StartChoice"
	EndpointChoiceNameEndChoice   EndpointChoiceName = "EndChoice"
	EndpointChoiceNameAvoid       EndpointChoiceName = "AvoidChoice"
	EndpointChoiceNamePassThrough EndpointChoiceName = "PassThroughChoice"
)

type EndpointChoice struct {
	SlotID         string             `json:"slotId"`
	Name           EndpointChoiceName `json:"name"`
	RequestedLabel string             `json:"requestedLabel"`
	Choices        LocationChoices    `json:"choices"`
}

type EndpointChoices []EndpointChoice
type EndpointAnswers []LocationAnswer

type LocationAnswer struct {
	SlotID      string    `json:"slotId,omitempty"`
	MessageID   uuid.UUID `json:"messageId"`
	ChoiceIndex int       `json:"choiceIndex"`
	Location    Location  `json:"location"`
}

type FlightRoute struct {
	Terrain        *RouteTerrain       `json:"terrain,omitempty"`
	Obstacles      *ObstacleCoverage   `json:"obstacles,omitempty"`
	DetourReasons  []RouteDetourReason `json:"detourReasons,omitempty"`
	Weather        *RouteWeather       `json:"weather,omitempty"`
	Geometry       RouteLine           `json:"geometry,omitzero"`
	DistanceMeters float64             `json:"distanceMeters"`
	Label          string              `json:"label"`
	Status         string              `json:"status,omitempty"`
	Detail         string              `json:"detail,omitempty"`
	KeepOutZones   []KeepOutZone       `json:"keepOutZones,omitempty"`
	Coverage       *AirspaceCoverage   `json:"coverage,omitempty"`
}

type RouteLine struct {
	Type        string       `json:"type"`
	Coordinates [][2]float64 `json:"coordinates"`
}

type KeepOutZone struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Source        string          `json:"source"`
	Attribution   string          `json:"attribution,omitempty"`
	Geometry      json.RawMessage `json:"geometry"`
	DirectBlocker bool            `json:"directBlocker,omitempty"`
}

type ZoneSummary struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Source string `json:"source"`
}

type AirspaceZone struct {
	ZoneSummary
	Attribution string          `json:"attribution,omitempty"`
	Geometry    json.RawMessage `json:"geometry"`
}

type AirspaceZones []AirspaceZone

func (zones AirspaceZones) Summaries() []ZoneSummary {
	summaries := make([]ZoneSummary, 0, len(zones))
	for _, zone := range zones {
		summaries = append(summaries, zone.ZoneSummary)
	}
	return summaries
}

func (zones *AirspaceZones) Scan(src any) error { return scanRouteJSON(src, zones) }
func (zones AirspaceZones) Value() (driver.Value, error) {
	if zones == nil {
		return nil, nil
	}
	return json.Marshal(zones)
}

type AirspaceCoverage struct {
	Status                string            `json:"status"`
	Datasets              []CoverageDataset `json:"datasets,omitempty"`
	Unchecked             []string          `json:"unchecked"`
	AltitudeCheck         string            `json:"altitudeCheck"`
	AltitudeFt            *float64          `json:"altitudeFt,omitempty"`
	CeilingFt             *float64          `json:"ceilingFt,omitempty"`
	Terrain               *PointCoverage    `json:"terrain,omitempty"`
	Airports              *PointCoverage    `json:"airports,omitempty"`
	PublishedKeepOutZones *PointCoverage    `json:"publishedKeepOutZones,omitempty"`
}

type PointCoverage struct {
	Status     string     `json:"status"`
	Source     string     `json:"source"`
	FreshUntil *time.Time `json:"freshUntil,omitempty"`
}

type CoverageDataset struct {
	Source              string    `json:"source"`
	Country             string    `json:"country"`
	FreshUntil          time.Time `json:"freshUntil"`
	BoundaryAttribution string    `json:"boundaryAttribution,omitempty"`
}

type RouteOptions struct {
	MinTerrainClearanceFt *float64 `json:"minTerrainClearanceFt,omitempty"`
	WeatherAware          bool     `json:"weatherAware,omitempty"`
	AircraftModel         string   `json:"aircraftModel,omitempty"`
	DepartureAt           string   `json:"departureAt,omitempty"`
	CruiseAirspeedMps     *float64 `json:"cruiseAirspeedMps,omitempty"`
	MaxWindSpeedMps       *float64 `json:"maxWindSpeedMps,omitempty"`
	ExtraClearanceMeters  float64  `json:"extraClearanceMeters"`
	AltitudeFt            *float64 `json:"altitudeFt,omitempty"`
	CeilingFt             *float64 `json:"ceilingFt,omitempty"`
	Profile               string   `json:"profile,omitempty"`
	Preview               bool     `json:"preview,omitempty"`
}

type PublicEndpointUpdate struct {
	SlotID   string             `json:"slotId"`
	Name     EndpointChoiceName `json:"name"`
	Resolved *Location          `json:"resolved"`
	Removed  bool               `json:"removed,omitempty"`
}

type SlotUpdate struct {
	SlotID string             `json:"slotId"`
	Name   EndpointChoiceName `json:"name"`
	EndpointUpdate
	Removed      bool     `json:"removed,omitempty"`
	RadiusMeters *float64 `json:"radiusMeters,omitempty"`
}

// A present update replaces the endpoint, even when no location was found.
type EndpointUpdate struct {
	Resolved *Location `json:"resolved"`
	Query    string    `json:"query"`
	Bias     string    `json:"bias,omitempty"`
}

type RouteMetadata struct {
	Updates []SlotUpdate    `json:"updates,omitempty"`
	Options *RouteOptions   `json:"options,omitempty"`
	Start   *EndpointUpdate `json:"start,omitempty"`
	End     *EndpointUpdate `json:"end,omitempty"`
}

func (c *EndpointChoices) Scan(src any) error { return scanRouteJSON(src, c) }
func (a *EndpointAnswers) Scan(src any) error { return scanRouteJSON(src, a) }
func (c EndpointChoices) Value() (driver.Value, error) {
	if c == nil {
		return nil, nil
	}
	return json.Marshal(c)
}
func (a EndpointAnswers) Value() (driver.Value, error) {
	if a == nil {
		return nil, nil
	}
	return json.Marshal(a)
}

func (c *LocationChoices) Scan(src any) error { return scanRouteJSON(src, c) }
func (a *LocationAnswer) Scan(src any) error  { return scanRouteJSON(src, a) }
func (r *FlightRoute) Scan(src any) error     { return scanRouteJSON(src, r) }
func (m *RouteMetadata) Scan(src any) error   { return scanRouteJSON(src, m) }

func (c LocationChoices) Value() (driver.Value, error) {
	if c == nil {
		return nil, nil
	}
	return json.Marshal(c)
}

func (a LocationAnswer) Value() (driver.Value, error) { return json.Marshal(a) }
func (r FlightRoute) Value() (driver.Value, error)    { return json.Marshal(r) }
func (m RouteMetadata) Value() (driver.Value, error)  { return json.Marshal(m) }

func scanRouteJSON[T any](src any, dest *T) error {
	var value T
	switch data := src.(type) {
	case nil:
	case []byte:
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
	case string:
		if err := json.Unmarshal([]byte(data), &value); err != nil {
			return err
		}
	default:
		return fmt.Errorf("scan route JSON: unsupported input %T", src)
	}
	*dest = value
	return nil
}
