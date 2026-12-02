package tools

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/somtoJF/flightGIS/internal/model"
)

func updateOptions(previous model.RouteOptions, arguments string) (model.RouteOptions, error) {
	next := previous
	var flags struct {
		Altitude  json.RawMessage `json:"altitudeFt"`
		Ceiling   json.RawMessage `json:"ceilingFt"`
		Clearance *float64        `json:"extraClearanceMeters"`
		Profile   *string         `json:"profile"`
		Preview   *bool           `json:"preview"`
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
	if flags.Preview != nil {
		next.Preview = *flags.Preview
	}
	if flags.Altitude != nil || flags.Ceiling != nil {
		next.AltitudeFt, next.CeilingFt = nil, nil
		if !setAltitude(flags.Altitude, &next.AltitudeFt) || !setAltitude(flags.Ceiling, &next.CeilingFt) ||
			(next.AltitudeFt != nil && next.CeilingFt != nil) {
			return next, errors.New("Provide either an altitude or ceiling between 0 and 60,000 ft AGL.")
		}
	}
	return next, nil
}

func setAltitude(raw json.RawMessage, target **float64) bool {
	return len(raw) == 0 || (json.Unmarshal(raw, target) == nil && (*target == nil || (**target >= 0 && **target <= 60000)))
}

func equalOptions(a, b model.RouteOptions) bool {
	return a.ExtraClearanceMeters == b.ExtraClearanceMeters && a.Profile == b.Profile && a.Preview == b.Preview &&
		sameNumber(a.AltitudeFt, b.AltitudeFt) && sameNumber(a.CeilingFt, b.CeilingFt)
}
