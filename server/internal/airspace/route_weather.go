package airspace

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
	"github.com/somtoJF/flightGIS/internal/weather"
)

const (
	samplingDegrees  = 0.25
	maxForecastCells = 256
	maxFlightTime    = 48 * time.Hour
	retryWeather     = "Retry weather-aware routing for this route with the same inputs."
)

var (
	errWeatherLimit       = errors.New("wind exceeds the aircraft limit")
	errWeatherSearchLimit = errors.New("weather route search limit reached")
)

type weatherGrid struct {
	terrain    *terrainCheck
	ctx        context.Context
	provider   weather.Provider
	start, end time.Time
	deadline   time.Time
	options    model.RouteOptions
	height     float64
	cache      map[cell]model.WeatherCell
}

func newWeatherGrid(ctx context.Context, provider weather.Provider, options model.RouteOptions, departure time.Time) *weatherGrid {
	start := departure.UTC().Truncate(time.Hour)
	// Stay within the end of the provider's 16-day forecast window.
	end := minTime(start.Add(maxFlightTime), time.Now().UTC().Truncate(24*time.Hour).Add(16*24*time.Hour-time.Hour))
	return &weatherGrid{ctx: ctx, provider: provider, start: start, end: end, options: options,
		deadline: departure.Add(maxFlightTime), height: *options.AltitudeFt * 0.3048, cache: make(map[cell]model.WeatherCell)}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func samplingCell(p point) cell {
	return cell{
		x: min(719, int(math.Floor(p[0]/samplingDegrees))),
		y: min(359, int(math.Floor(p[1]/samplingDegrees))),
	}
}

func samplingBounds(key cell) [4]float64 {
	return [4]float64{float64(key.x) * samplingDegrees, float64(key.y) * samplingDegrees,
		float64(key.x+1) * samplingDegrees, float64(key.y+1) * samplingDegrees}
}

func spatialPieces(a, b point) []point {
	breaks := []float64{0, 1}
	for axis := range a {
		lo, hi := min(a[axis], b[axis]), max(a[axis], b[axis])
		for boundary := (math.Floor(lo/samplingDegrees) + 1) * samplingDegrees; boundary < hi; boundary += samplingDegrees {
			breaks = append(breaks, (boundary-a[axis])/(b[axis]-a[axis]))
		}
	}
	sort.Float64s(breaks)
	points := make([]point, 0, len(breaks))
	for _, fraction := range breaks {
		p := along(a, b, fraction)
		if len(points) == 0 || points[len(points)-1] != p {
			points = append(points, p)
		}
	}
	return points
}

func along(a, b point, fraction float64) point {
	if fraction == 1 {
		return b
	}
	return point{a[0] + (b[0]-a[0])*fraction, a[1] + (b[1]-a[1])*fraction}
}

func (g *weatherGrid) prefetch(path []point) error {
	seen := make(map[cell]bool)
	var needed []cell
	for i := 1; i < len(path); i++ {
		if math.Abs(path[i][0]-path[i-1][0]) > 180 {
			return errWeatherSearchLimit
		}
		pieces := spatialPieces(path[i-1], path[i])
		for j := 1; j < len(pieces); j++ {
			key := samplingCell(along(pieces[j-1], pieces[j], 0.5))
			if !seen[key] {
				seen[key] = true
				needed = append(needed, key)
			}
		}
	}
	if len(needed) > maxForecastCells {
		return errWeatherSearchLimit
	}
	for batch := range slices.Chunk(needed, weather.BatchSize) {
		if err := g.fetch(batch); err != nil {
			return err
		}
	}
	return nil
}

func (g *weatherGrid) fetch(keys []cell) error {
	if g.provider == nil || g.end.Before(g.start) || g.ctx.Err() != nil {
		return weather.ErrUnavailable
	}
	points := make([]model.Coordinates, 0, len(keys))
	for _, key := range keys {
		box := samplingBounds(key)
		points = append(points, model.Coordinates{Lng: (box[0] + box[2]) / 2, Lat: (box[1] + box[3]) / 2})
	}
	replies, err := g.provider.Forecast(g.ctx, points, g.start, g.end)
	if err != nil || len(replies) != len(keys) {
		for _, key := range keys {
			g.cache[key] = model.WeatherCell{Bounds: samplingBounds(key)}
		}
		return weather.ErrUnavailable
	}
	for i, key := range keys {
		data := replies[i]
		g.cache[key] = model.WeatherCell{Bounds: samplingBounds(key), GridCenter: data.GridCenter, Source: data.Source, Hours: data.Hours}
	}
	return nil
}

// Search explores neighboring cells. Fetch them together under the same provider request.
func (g *weatherGrid) nearbyUncached(center cell) []cell {
	keys := []cell{center}
	for _, step := range neighbors {
		key := cell{x: center.x + step.x, y: center.y + step.y}
		if key.x < -720 || key.x > 719 || key.y < -360 || key.y > 359 {
			continue
		}
		if _, seen := g.cache[key]; !seen && len(g.cache)+len(keys) < maxForecastCells {
			keys = append(keys, key)
		}
	}
	return keys
}

func (g *weatherGrid) sample(key cell, at time.Time) (model.WeatherHour, error) {
	if at.Before(g.start) || !at.Before(g.deadline) {
		return model.WeatherHour{}, errWeatherSearchLimit
	}
	if _, exists := g.cache[key]; !exists {
		if len(g.cache) >= maxForecastCells {
			return model.WeatherHour{}, errWeatherSearchLimit
		}
		if err := g.fetch(g.nearbyUncached(key)); err != nil {
			return model.WeatherHour{}, err
		}
	}
	hour := at.UTC().Truncate(time.Hour)
	for _, sample := range g.cache[key].Hours {
		if sample.Hour.Equal(hour) {
			return sample, nil
		}
	}
	return model.WeatherHour{}, weather.ErrUnavailable
}

type weatherTrace struct {
	hours         map[time.Time]bool
	cells         map[cell]bool
	segments      []model.RouteWindSegment
	rain, thunder bool
}

func newWeatherTrace() *weatherTrace {
	return &weatherTrace{hours: make(map[time.Time]bool), cells: make(map[cell]bool)}
}

func (g *weatherGrid) traverse(from, to point, at time.Time, trace *weatherTrace) (time.Time, error) {
	pieces := spatialPieces(from, to)
	for i := 1; i < len(pieces); i++ {
		var err error
		at, err = g.traverseCell(pieces[i-1], pieces[i], at, trace)
		if err != nil {
			return at, err
		}
	}
	return at, nil
}

func (g *weatherGrid) traverseCell(from, to point, at time.Time, trace *weatherTrace) (time.Time, error) {
	key := samplingCell(along(from, to, 0.5))
	distance := Haversine(from, to)
	if distance == 0 {
		return at, nil
	}
	for fraction := 0.0; fraction < 1; {
		if g.ctx.Err() != nil {
			return at, weather.ErrUnavailable
		}
		hour, err := g.sample(key, at)
		if err != nil {
			return at, err
		}
		if trace != nil {
			trace.cells[key], trace.hours[hour.Hour.UTC()] = true, true
			trace.rain = trace.rain || hour.PrecipitationMm > 0
			trace.thunder = trace.thunder || weather.Thunderstorm(hour.WeatherCode)
		}
		if weather.PeakWind(hour) > *g.options.MaxWindSpeedMps {
			return at, errWeatherLimit
		}
		p := along(from, to, fraction)
		speed, components, status := weather.Groundspeed(*g.options.CruiseAirspeedMps, trueCourse(p, to), weather.WindAtHeight(hour, g.height))
		if status != "" {
			return at, errors.New(status)
		}
		nextHour := at.Truncate(time.Hour).Add(time.Hour)
		seconds := distance * (1 - fraction) / speed
		nextAt := nextHour
		endFraction := 1.0
		if seconds <= nextHour.Sub(at).Seconds() {
			nextAt = at.Add(time.Duration(math.Round(seconds * float64(time.Second))))
		} else {
			endFraction = min(1, fraction+speed*nextHour.Sub(at).Seconds()/distance)
		}
		if nextAt.After(g.deadline) {
			return at, errWeatherSearchLimit
		}
		if trace != nil {
			trace.segments = append(trace.segments, model.RouteWindSegment{From: p, To: along(from, to, endFraction),
				StartAt: at, EndAt: nextAt, GroundspeedMps: speed, WindComponents: components})
		}
		fraction, at = endFraction, nextAt
	}
	return at, nil
}

func trueCourse(a, b point) float64 {
	const radians = math.Pi / 180
	from, to := a[1]*radians, b[1]*radians
	dLng := (b[0] - a[0]) * radians
	east := math.Sin(dLng) * math.Cos(to)
	north := math.Cos(from)*math.Sin(to) - math.Sin(from)*math.Cos(to)*math.Cos(dLng)
	return math.Mod(math.Atan2(east, north)/radians+360, 360)
}

func (g *weatherGrid) evaluate(path []point, departure time.Time, trace *weatherTrace) (time.Time, error) {
	at := departure
	for i := 1; i < len(path); i++ {
		var err error
		at, err = g.traverse(path[i-1], path[i], at, trace)
		if err != nil {
			return at, err
		}
	}
	return at, nil
}

func (g *weatherGrid) departureWindConflict(start point, departure time.Time) string {
	key := samplingCell(start)
	box := samplingBounds(key)
	// At a cell boundary, different departure headings can sample different winds.
	if start[0] <= box[0] || start[0] >= box[2] || start[1] <= box[1] || start[1] >= box[3] {
		return ""
	}
	hour, err := g.sample(key, departure)
	if err != nil || weather.PeakWind(hour) <= *g.options.MaxWindSpeedMps {
		return ""
	}
	return fmt.Sprintf("Draft found, but forecast peak wind near the start at departure is %.1f m/s, above the %.1f m/s limit.",
		weather.PeakWind(hour), *g.options.MaxWindSpeedMps)
}

func (g *weatherGrid) saveTrace(result *model.RouteWeather, traces ...*weatherTrace) {
	hours := make(map[time.Time]bool)
	cells := make(map[cell]bool)
	for _, trace := range traces {
		for hour := range trace.hours {
			hours[hour] = true
		}
		for key := range trace.cells {
			cells[key] = true
		}
	}
	for hour := range hours {
		result.CheckedHours = append(result.CheckedHours, hour)
	}
	slices.SortFunc(result.CheckedHours, time.Time.Compare)
	hours[g.start] = true
	for key := range cells {
		item := g.cache[key]
		item.Hours = slices.DeleteFunc(slices.Clone(item.Hours), func(hour model.WeatherHour) bool { return !hours[hour.Hour.UTC()] })
		result.Cells = append(result.Cells, item)
	}
	slices.SortFunc(result.Cells, func(a, b model.WeatherCell) int {
		return slices.Compare(a.Bounds[:], b.Bounds[:])
	})
}

func (p Planner) applyWeather(ctx context.Context, request Request, baseline *model.FlightRoute, zones []zone, airspaceChecked bool) (*model.FlightRoute, error) {
	options := request.Options
	if options.AltitudeFt == nil {
		baseline.Weather = &model.RouteWeather{Status: "unavailable",
			Detail: "Weather ETA unavailable for automatic cruise, which varies in height above ground."}
		return baseline, nil
	}
	departure, err := weather.ParseTime(options.DepartureAt)
	if err != nil || options.CruiseAirspeedMps == nil || !weather.Positive(*options.CruiseAirspeedMps) ||
		options.MaxWindSpeedMps == nil || !weather.Positive(*options.MaxWindSpeedMps) ||
		!weather.Finite(*options.AltitudeFt) || *options.AltitudeFt < 0 {
		return nil, errors.New("Weather-aware routing requires departure with timezone, cruise airspeed, max wind speed, and flight altitude AGL.")
	}
	if len(baseline.Geometry.Coordinates) < 2 || options.Preview || !recreational(options.Profile) {
		return baseline, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	g := newWeatherGrid(ctx, p.Weather, options, departure)
	if p.Terrain != nil {
		if baseline.Terrain != nil && baseline.Terrain.Status == "checked" {
			g.terrain = newTerrainCheck(ctx, p.Terrain, options)
		} else {
			airspaceChecked = false
		}
	}
	result := &model.RouteWeather{DepartureAt: departure, MaxWindSpeedMps: *options.MaxWindSpeedMps,
		WindHeightMeters: min(120, max(10, g.height)), HeightClamped: g.height < 10 || g.height > 120}
	baseline.Weather = result
	baselineTrace := newWeatherTrace()
	path := baseline.Geometry.Coordinates
	err = g.prefetch(path)
	var arrival time.Time
	if err == nil {
		arrival, err = g.evaluate(path, departure, baselineTrace)
	}

	final, finalTrace := baseline, baselineTrace
	var departureConflict string
	if errors.Is(err, errWeatherLimit) {
		departureConflict = g.departureWindConflict(path[0], departure)
	}
	if departureConflict == "" && err != nil && !errors.Is(err, weather.ErrUnavailable) && !errors.Is(err, errWeatherSearchLimit) && airspaceChecked {
		final, finalTrace, arrival, err = p.weatherDetour(ctx, request, zones, g, departure, err)
	}
	if err != nil {
		g.saveTrace(result, baselineTrace)
		if errors.Is(err, weather.ErrUnavailable) {
			result.Status, result.Detail, result.RetryPrompt = "unavailable", "Weather unavailable. Airspace draft shown.", retryWeather
		} else if departureConflict != "" {
			result.Status, result.Detail = "conflict", departureConflict
		} else {
			result.Status, result.Detail = "conflict", weatherConflictDetail(err)
		}
		if result.Status == "unavailable" {
			baseline.Label += " · Weather unavailable"
		} else {
			baseline.Label += " · Weather conflict"
		}
		return baseline, nil
	}
	final.Weather = result
	result.Status, result.ArrivalAt, result.DurationSeconds = "checked", &arrival, arrival.Sub(departure).Seconds()
	result.Detoured = final != baseline
	result.Segments = finalTrace.segments
	if finalTrace.rain {
		result.Warnings = append(result.Warnings, "Precipitation forecast along the route.")
	}
	if finalTrace.thunder {
		result.Warnings = append(result.Warnings, "Thunderstorms forecast along the route.")
	}
	g.saveTrace(result, baselineTrace, finalTrace)
	if final.Coverage != nil {
		final.Coverage.Unchecked = slices.DeleteFunc(final.Coverage.Unchecked, func(check string) bool { return check == "weather" })
	}
	if final.Label == directLabel {
		final.Label = "Direct preview · airspace coverage unavailable."
	}
	return final, nil
}

func weatherConflictDetail(err error) string {
	switch {
	case errors.Is(err, errWeatherLimit):
		return "Draft found, but the wind exceeds the requested limit and no detour was verified within the search limits."
	case errors.Is(err, errWeatherSearchLimit):
		return "Draft found, but the weather check reached its search limit."
	case err.Error() == weather.CannotMaintainTrack:
		return "Draft found, but crosswinds prevent maintaining the planned track and no detour was verified within the search limits."
	case err.Error() == weather.NoForwardProgress:
		return "Draft found, but the wind prevents forward progress and no detour was verified within the search limits."
	default:
		return "Draft found, but no route passed the weather check for this departure."
	}
}
