package tools

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/somtoJF/flightGIS/internal/model"
	"github.com/somtoJF/flightGIS/internal/weather"
)

func updateOptions(previous model.RouteOptions, arguments string) (model.RouteOptions, error) {
	next := previous
	var flags struct {
		WeatherAware      *bool           `json:"weatherAware"`
		AircraftModel     *string         `json:"aircraftModel"`
		DepartureAt       *string         `json:"departureAt"`
		CruiseAirspeedMps *float64        `json:"cruiseAirspeedMps"`
		MaxWindSpeedMps   *float64        `json:"maxWindSpeedMps"`
		Altitude          json.RawMessage `json:"altitudeFt"`
		Ceiling           json.RawMessage `json:"ceilingFt"`
		TerrainClearance  json.RawMessage `json:"minTerrainClearanceFt"`
		Clearance         *float64        `json:"extraClearanceMeters"`
		Profile           *string         `json:"profile"`
		Preview           *bool           `json:"preview"`
	}
	if err := json.Unmarshal([]byte(arguments), &flags); err != nil {
		return next, errors.New("Provide valid route options.")
	}
	if flags.Clearance != nil {
		if *flags.Clearance < 0 || *flags.Clearance > maxRadius {
			return next, errors.New("Extra clearance must be between 0 and 50,000 meters.")
		}
		next.ExtraClearanceMeters = *flags.Clearance
	}
	if flags.Profile != nil {
		next.Profile = strings.ToLower(strings.TrimSpace(*flags.Profile))
	}
	if flags.Altitude != nil || flags.Ceiling != nil {
		next.AltitudeFt, next.CeilingFt = nil, nil
		if !setAltitude(flags.Altitude, &next.AltitudeFt) || !setAltitude(flags.Ceiling, &next.CeilingFt) ||
			(next.AltitudeFt != nil && next.CeilingFt != nil) {
			return next, errors.New("Provide either an altitude or ceiling between 0 and 60,000 ft AGL.")
		}
	}
	if !setAltitude(flags.TerrainClearance, &next.MinTerrainClearanceFt) {
		return previous, errors.New("Minimum terrain clearance must be between 0 and 60,000 ft.")
	}
	ceiling := model.DefaultRouteCeilingFt
	if next.CeilingFt != nil {
		ceiling = *next.CeilingFt
	}
	if next.AltitudeFt == nil && next.TerrainClearanceFt() > ceiling {
		return previous, errors.New("Minimum terrain clearance cannot exceed the AGL ceiling.")
	}
	if flags.DepartureAt != nil {
		if _, err := weather.ParseTime(*flags.DepartureAt); err != nil {
			return previous, err
		}
		next.DepartureAt = *flags.DepartureAt
	}
	if flags.AircraftModel != nil {
		model := strings.Join(strings.Fields(*flags.AircraftModel), " ")
		if !strings.EqualFold(model, previous.AircraftModel) {
			next.AircraftModel = model
			next.CruiseAirspeedMps = nil
			next.MaxWindSpeedMps = nil
		}
	}
	if flags.CruiseAirspeedMps != nil {
		if !weather.Positive(*flags.CruiseAirspeedMps) {
			return previous, errors.New("Cruise airspeed must be positive and finite.")
		}
		next.CruiseAirspeedMps = flags.CruiseAirspeedMps
	}
	if flags.MaxWindSpeedMps != nil {
		if !weather.Positive(*flags.MaxWindSpeedMps) {
			return previous, errors.New("Max wind speed must be positive and finite.")
		}
		next.MaxWindSpeedMps = flags.MaxWindSpeedMps
	}
	if flags.DepartureAt != nil || flags.CruiseAirspeedMps != nil || flags.MaxWindSpeedMps != nil {
		next.WeatherAware = true
	}
	if flags.WeatherAware != nil {
		next.WeatherAware = *flags.WeatherAware
	}
	// An explicit preview replaces inherited weather mode. Weather requests
	// also repair saved routes where both flags were set.
	if flags.Preview != nil {
		next.Preview = *flags.Preview
		if next.Preview && flags.WeatherAware == nil {
			next.WeatherAware = false
		}
	}
	if next.WeatherAware {
		next.Preview = false
	}
	return next, nil
}

func setAltitude(raw json.RawMessage, target **float64) bool {
	return len(raw) == 0 || (json.Unmarshal(raw, target) == nil && (*target == nil || (**target >= 0 && **target <= 60000)))
}

func equalOptions(a, b model.RouteOptions) bool {
	return a.ExtraClearanceMeters == b.ExtraClearanceMeters && a.Profile == b.Profile && a.Preview == b.Preview &&
		sameNumber(a.MinTerrainClearanceFt, b.MinTerrainClearanceFt) && sameNumber(a.AltitudeFt, b.AltitudeFt) && sameNumber(a.CeilingFt, b.CeilingFt) &&
		a.WeatherAware == b.WeatherAware && a.DepartureAt == b.DepartureAt && a.AircraftModel == b.AircraftModel &&
		sameNumber(a.CruiseAirspeedMps, b.CruiseAirspeedMps) && sameNumber(a.MaxWindSpeedMps, b.MaxWindSpeedMps)
}

func missingWeatherInputs(options model.RouteOptions) []string {
	if !options.WeatherAware || options.AltitudeFt == nil {
		return nil
	}
	var missing []string
	if options.DepartureAt == "" {
		missing = append(missing, "departure time with timezone offset")
	}
	if options.CruiseAirspeedMps == nil {
		missing = append(missing, "cruise airspeed (m/s)")
	}
	if options.MaxWindSpeedMps == nil {
		missing = append(missing, "aircraft max wind speed (m/s)")
	}
	return missing
}
