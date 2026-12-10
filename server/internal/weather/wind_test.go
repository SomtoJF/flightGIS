package weather

import (
	"math"
	"testing"

	"github.com/somtoJF/flightGIS/internal/model"
)

func TestGroundspeed(t *testing.T) {
	for _, tt := range []struct {
		name                                     string
		course, speed, from, ground, head, cross float64
		status                                   string
	}{
		{name: "calm", course: 270, ground: 10},
		{name: "headwind", course: 90, speed: 3, from: 90, ground: 7, head: 3},
		{name: "tailwind", course: 90, speed: 3, from: 270, ground: 13, head: -3},
		{name: "crosswind from right", course: 90, speed: 6, from: 180, ground: 8, cross: 6},
		{name: "reversed course", course: 270, speed: 6, from: 180, ground: 8, cross: -6},
		{name: "reversed headwind", course: 270, speed: 3, from: 90, ground: 13, head: -3},
		{name: "wrapping", course: 359, speed: 3, from: 1, ground: 7.001279, head: 2.998172, cross: 0.104699},
		{name: "impossible crosswind", speed: 11, from: 90, cross: 11, status: CannotMaintainTrack},
		{name: "no progress", speed: 10, head: 10, status: NoForwardProgress},
		{name: "exact crosswind", speed: 10, from: 270, cross: -10, status: NoForwardProgress},
	} {
		t.Run(tt.name, func(t *testing.T) {
			speed, components, status := Groundspeed(10, tt.course, model.Wind{SpeedMps: tt.speed, FromDeg: tt.from})
			if math.Abs(speed-tt.ground) > 1e-6 || math.Abs(components.HeadwindMps-tt.head) > 1e-6 ||
				math.Abs(components.CrosswindFromRightMps-tt.cross) > 1e-6 || status != tt.status {
				t.Fatalf("speed %.9f, components %+v, status %q", speed, components, status)
			}
		})
	}
}

func TestInterpolateWindThroughNorth(t *testing.T) {
	hour := model.WeatherHour{Wind10m: model.Wind{SpeedMps: 10, FromDeg: 350}, Wind80m: model.Wind{SpeedMps: 10, FromDeg: 10}}
	wind := WindAtHeight(hour, 45)
	if math.Abs(wind.FromDeg) > 1e-6 || math.Abs(wind.SpeedMps-9.84807753) > 1e-6 {
		t.Fatalf("interpolated wind: %+v", wind)
	}
	if WindAtHeight(hour, -5) != hour.Wind10m || WindAtHeight(hour, 300) != hour.Wind120m {
		t.Fatal("out-of-range height did not use nearest sample")
	}
}
