package model

import "time"

const DefaultRouteCeilingFt = 400.0
const DefaultTerrainClearanceFt = 100.0

func (o RouteOptions) TerrainClearanceFt() float64 {
	if o.MinTerrainClearanceFt != nil {
		return *o.MinTerrainClearanceFt
	}
	return DefaultTerrainClearanceFt
}

type RouteTerrain struct {
	Status                  string               `json:"status"`
	Coverage                string               `json:"coverage"`
	Source                  string               `json:"source"`
	Detail                  string               `json:"detail,omitempty"`
	Mode                    string               `json:"mode"`
	ClimbPerformance        string               `json:"climbPerformance"`
	MinTerrainClearanceFt   float64              `json:"minTerrainClearanceFt"`
	CorridorHalfWidthMeters float64              `json:"corridorHalfWidthMeters"`
	CruiseElevationFt       *float64             `json:"cruiseElevationFt,omitempty"`
	HeightAboveTakeoffFt    *float64             `json:"heightAboveTakeoffFt,omitempty"`
	TightestClearanceFt     *float64             `json:"tightestClearanceFt,omitempty"`
	Samples                 []RouteTerrainSample `json:"samples,omitempty"`
}

type RouteTerrainSample struct {
	FromMeters   float64  `json:"fromMeters"`
	ToMeters     float64  `json:"toMeters"`
	SurfaceMinFt *float64 `json:"surfaceMinFt,omitempty"`
	SurfaceMaxFt *float64 `json:"surfaceMaxFt,omitempty"`
	FlightMinFt  *float64 `json:"flightMinFt,omitempty"`
	FlightMaxFt  *float64 `json:"flightMaxFt,omitempty"`
}

type RouteDetourReason struct {
	Kind        string     `json:"kind"`
	Name        string     `json:"name"`
	Coordinates [2]float64 `json:"coordinates"`
}

type ObstacleCoverage struct {
	Status              string     `json:"status"`
	Source              string     `json:"source"`
	Effective           string     `json:"effective,omitempty"`
	FreshUntil          *time.Time `json:"freshUntil,omitempty"`
	MinimumHeightMeters int        `json:"minimumHeightMeters"`
}
