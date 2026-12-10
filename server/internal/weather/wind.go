package weather

import (
	"errors"
	"math"
	"regexp"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
)

const (
	CannotMaintainTrack = "cannot maintain track"
	NoForwardProgress   = "no forward progress"
)

var offsetSuffix = regexp.MustCompile(`(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

func ParseTime(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil || !offsetSuffix.MatchString(value) {
		return time.Time{}, errors.New("Provide an RFC3339 date and time with an explicit timezone offset.")
	}
	return parsed, nil
}

func Finite(value float64) bool   { return !math.IsNaN(value) && !math.IsInf(value, 0) }
func Positive(value float64) bool { return value > 0 && Finite(value) }

func Groundspeed(airspeed, course float64, wind model.Wind) (float64, model.WindComponents, string) {
	bearing := math.Mod(wind.FromDeg-course+360, 360)
	angle := bearing * math.Pi / 180
	headwind := wind.SpeedMps * math.Cos(angle)
	crosswind := wind.SpeedMps * math.Sin(angle)
	switch bearing {
	case 90, 270:
		headwind = 0
	case 0, 180:
		crosswind = 0
	}
	components := model.WindComponents{HeadwindMps: headwind, CrosswindFromRightMps: crosswind}
	ratio := math.Abs(crosswind / airspeed)
	if ratio > 1 {
		return 0, components, CannotMaintainTrack
	}
	alongTrack := airspeed * math.Sqrt(1-ratio*ratio)
	speed := alongTrack - headwind
	if headwind > 0 && wind.SpeedMps < airspeed && speed < airspeed*1e-8 {
		// Rationalize the difference when the two terms nearly cancel.
		speed = (airspeed - wind.SpeedMps) * ((1 + wind.SpeedMps/airspeed) / (alongTrack/airspeed + headwind/airspeed))
	}
	if speed <= 0 || (headwind >= 0 && wind.SpeedMps >= airspeed) {
		return 0, components, NoForwardProgress
	}
	return speed, components, ""
}

func WindAtHeight(hour model.WeatherHour, height float64) model.Wind {
	switch {
	case height <= 10:
		return hour.Wind10m
	case height < 80:
		return blend(hour.Wind10m, hour.Wind80m, (height-10)/70)
	case height < 120:
		return blend(hour.Wind80m, hour.Wind120m, (height-80)/40)
	default:
		return hour.Wind120m
	}
}

func blend(a, b model.Wind, fraction float64) model.Wind {
	aAngle, bAngle := a.FromDeg*math.Pi/180, b.FromDeg*math.Pi/180
	east := (1-fraction)*a.SpeedMps*math.Sin(aAngle) + fraction*b.SpeedMps*math.Sin(bAngle)
	north := (1-fraction)*a.SpeedMps*math.Cos(aAngle) + fraction*b.SpeedMps*math.Cos(bAngle)
	return model.Wind{SpeedMps: math.Hypot(east, north), FromDeg: math.Mod(math.Atan2(east, north)*180/math.Pi+360, 360)}
}

func PeakWind(hour model.WeatherHour) float64 {
	return max(hour.Gust10mMps, hour.Wind10m.SpeedMps, hour.Wind80m.SpeedMps, hour.Wind120m.SpeedMps)
}

func Thunderstorm(code int) bool { return code == 95 || code == 96 || code == 99 }
