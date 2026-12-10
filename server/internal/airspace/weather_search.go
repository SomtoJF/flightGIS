package airspace

import (
	"container/heap"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
	"github.com/somtoJF/flightGIS/internal/weather"
	"gorm.io/gorm"
)

type timedCell struct {
	leg int
	cell
	bucket int64
}

type timedVisit struct {
	key      timedCell
	position point
	arrival  time.Time
	priority float64
	previous *timedVisit
}

type timedFrontier []*timedVisit

func (q timedFrontier) Len() int           { return len(q) }
func (q timedFrontier) Less(i, j int) bool { return q[i].priority < q[j].priority }
func (q timedFrontier) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *timedFrontier) Push(value any)    { *q = append(*q, value.(*timedVisit)) }
func (q *timedFrontier) Pop() any {
	last := len(*q) - 1
	value := (*q)[last]
	(*q)[last] = nil
	*q = (*q)[:last]
	return value
}

type weatherLeg struct {
	grid
	zones           []zone
	remainingMeters float64
}

func weatherLegs(points []point, zones []zone) []weatherLeg {
	var legs []weatherLeg
	for i := 1; i < len(points); i++ {
		if points[i-1] == points[i] {
			continue
		}
		g, ok := legGrid(points[i-1], points[i])
		if !ok {
			return nil
		}
		legs = append(legs, weatherLeg{grid: g, zones: g.localZones(zones)})
	}
	for i := len(legs) - 2; i >= 0; i-- {
		next := legs[i+1]
		legs[i].remainingMeters = next.remainingMeters + Haversine(next.start, next.end)
	}
	return legs
}

type timedSearch struct {
	weather         *weatherGrid
	departure       time.Time
	legs            []weatherLeg
	open            timedFrontier
	best            map[timedCell]time.Time
	missingForecast bool
}

func findWeatherDetour(g *weatherGrid, departure time.Time, points []point, zones []zone) ([]point, error) {
	legs := weatherLegs(points, zones)
	if len(legs) == 0 {
		return nil, errWeatherSearchLimit
	}
	start := &timedVisit{position: legs[0].start, arrival: departure}
	search := timedSearch{weather: g, departure: departure, legs: legs, open: timedFrontier{start},
		best: map[timedCell]time.Time{start.key: departure}}
	for popped := 0; len(search.open) > 0 && popped < 45_000 && g.ctx.Err() == nil; popped++ {
		current := heap.Pop(&search.open).(*timedVisit)
		if current.arrival.After(search.best[current.key]) {
			continue
		}
		if current.key.leg == len(legs) {
			var path []point
			for at := current; at != nil; at = at.previous {
				path = append(path, at.position)
			}
			slices.Reverse(path)
			return path, nil
		}
		search.expand(current)
	}
	if search.missingForecast {
		return nil, weather.ErrUnavailable
	}
	return nil, errWeatherSearchLimit
}

func (s *timedSearch) expand(current *timedVisit) {
	leg := s.legs[current.key.leg]
	// Try the required waypoint directly from the leg origin or from nearby grid nodes.
	if current.key.cell == (cell{}) || leg.distance(current.position, leg.end) <= 2*leg.step {
		s.enqueue(current, leg.end, timedCell{leg: current.key.leg + 1}, leg)
	}
	for _, direction := range neighbors {
		next := cell{current.key.x + direction.x, current.key.y + direction.y}
		to := leg.point(next)
		if leg.area.intersects(segmentBounds(to, to)) {
			s.enqueue(current, to, timedCell{leg: current.key.leg, cell: next}, leg)
		}
	}
}

func (s *timedSearch) enqueue(current *timedVisit, to point, key timedCell, leg weatherLeg) {
	if firstCollision(current.position, to, leg.zones) != nil {
		return
	}
	arrival, err := s.weather.traverse(current.position, to, current.arrival, nil)
	if err != nil {
		s.missingForecast = s.missingForecast || errors.Is(err, weather.ErrUnavailable)
		return
	}
	elapsed := arrival.Sub(s.departure)
	if elapsed > maxFlightTime {
		return
	}
	// Keep alternatives that can encounter different forecast hours downstream.
	key.bucket = arrival.Unix() / 300
	if best, ok := s.best[key]; ok && !arrival.Before(best) {
		return
	}
	s.best[key] = arrival
	remaining := Haversine(to, leg.end) + leg.remainingMeters
	topSpeed := *s.weather.options.CruiseAirspeedMps + *s.weather.options.MaxWindSpeedMps
	heap.Push(&s.open, &timedVisit{key: key, position: to, arrival: arrival,
		priority: elapsed.Seconds() + remaining/topSpeed, previous: current})
}

func (p Planner) weatherDetour(ctx context.Context, request Request, zones []zone, g *weatherGrid, departure time.Time, reason error) (*model.FlightRoute, *weatherTrace, time.Time, error) {
	points := make([]point, 0, len(request.Points))
	for _, required := range request.Points {
		points = append(points, point{required.Coordinates.Lng, required.Coordinates.Lat})
	}
	path, err := findWeatherDetour(g, departure, points, zones)
	if errors.Is(err, errWeatherSearchLimit) {
		err = reason
	}
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	trace := newWeatherTrace()
	arrival, err := g.evaluate(path, departure, trace)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	result, err := p.verifyWeatherDetour(ctx, request, zones, points, path)
	return result, trace, arrival, err
}

func (p Planner) verifyWeatherDetour(ctx context.Context, request Request, zones []zone, direct, path []point) (*model.FlightRoute, error) {
	relevant := make(map[string]bool)
	markBlockers(direct, zones, relevant)
	var result *model.FlightRoute
	err := p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		intersects, err := verifyRoute(tx, path, zones, relevant)
		if err != nil {
			return err
		}
		if intersects {
			return errWeatherSearchLimit
		}
		result, err = checkedResult(tx, path, path, request, zones, relevant, "draft", "Recreational draft · known keep-out zones checked.", "")
		return err
	})
	if err != nil {
		return nil, errWeatherSearchLimit
	}
	return result, nil
}
