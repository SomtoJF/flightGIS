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
	MessageText   string          `gorm:"not null" json:"messageText"`
	Suggestions   []string        `gorm:"type:jsonb;serializer:json" json:"suggestions,omitempty"`
	StartChoices  LocationChoices `gorm:"type:jsonb" json:"startChoices"`
	EndChoices    LocationChoices `gorm:"type:jsonb" json:"endChoices"`
	StartAnswer   *LocationAnswer `gorm:"type:jsonb" json:"startAnswer"`
	EndAnswer     *LocationAnswer `gorm:"type:jsonb" json:"endAnswer"`
	FlightRoute   *FlightRoute    `gorm:"type:jsonb" json:"flightRoute"`
	RouteMetadata *RouteMetadata  `gorm:"type:jsonb" json:"-"`
	CreatedAt     time.Time       `json:"createdAt"`
	UpdatedAt     time.Time       `json:"-"`
	DeletedAt     gorm.DeletedAt  `json:"-"`
}

// MarshalJSON projects endpoint changes for map replay while keeping metadata internal.
func (m Message) MarshalJSON() ([]byte, error) {
	type fields Message
	wire := struct {
		fields
		StartUpdate *publicEndpointUpdate `json:"startUpdate,omitempty"`
		EndUpdate   *publicEndpointUpdate `json:"endUpdate,omitempty"`
	}{fields: fields(m)}
	if m.RouteMetadata != nil {
		wire.StartUpdate = visibleEndpointUpdate(m.RouteMetadata.Start)
		wire.EndUpdate = visibleEndpointUpdate(m.RouteMetadata.End)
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
}

type LocationChoices []Location

type LocationAnswer struct {
	MessageID   uuid.UUID `json:"messageId"`
	ChoiceIndex int       `json:"choiceIndex"`
	Location    Location  `json:"location"`
}

type FlightRoute struct {
	Geometry       RouteLine `json:"geometry"`
	DistanceMeters float64   `json:"distanceMeters"`
	Label          string    `json:"label"`
}

type RouteLine struct {
	Type        string        `json:"type"`
	Coordinates [2][2]float64 `json:"coordinates"`
}

// A present update replaces the endpoint, even when no location was found.
type EndpointUpdate struct {
	Resolved *Location `json:"resolved"`
	Query    string    `json:"query"`
	Bias     string    `json:"bias,omitempty"`
}

type RouteMetadata struct {
	Start *EndpointUpdate `json:"start,omitempty"`
	End   *EndpointUpdate `json:"end,omitempty"`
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
