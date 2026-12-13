package airspace

import (
	"container/heap"
	"errors"
	"math"
	"slices"
)

const terrainSearchBudget = 15_000

type terrainKey struct {
	leg int
	cell
}

type terrainVisit struct {
	key                terrainKey
	position           point
	band               altitudeRange
	distance, priority float64
	previous           *terrainVisit
	discarded          bool
}

type terrainFrontier []*terrainVisit

func (q terrainFrontier) Len() int           { return len(q) }
func (q terrainFrontier) Less(i, j int) bool { return q[i].priority < q[j].priority }
func (q terrainFrontier) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *terrainFrontier) Push(value any)    { *q = append(*q, value.(*terrainVisit)) }
func (q *terrainFrontier) Pop() any {
	last := len(*q) - 1
	value := (*q)[last]
	(*q)[last] = nil
	*q = (*q)[:last]
	return value
}

type terrainSearch struct {
	check   *terrainCheck
	legs    []routeLeg
	open    terrainFrontier
	labels  map[terrainKey][]*terrainVisit
	missing bool
	limited bool
}

func findTerrainDetour(check *terrainCheck, direct []point, zones []zone) ([]point, error) {
	legs := routeLegs(direct, nil)
	if len(legs) == 0 {
		return nil, errTerrainLimit
	}
	for i := range legs {
		leg := &legs[i]
		distance := Haversine(leg.start, leg.end)
		leg.step = min(500, max(45, distance/32))
		leg.area = segmentBounds(leg.start, leg.end).pad(min(searchMargin-2000, max(500, distance*0.7)))
		leg.zones = leg.localZones(zones)
	}
	start := &terrainVisit{position: legs[0].start, band: anyAltitude}
	search := terrainSearch{check: check, legs: legs, open: terrainFrontier{start},
		labels: map[terrainKey][]*terrainVisit{start.key: {start}}}
	for popped := 0; len(search.open) > 0; popped++ {
		if popped >= terrainSearchBudget || check.ctx.Err() != nil || search.limited {
			return nil, errTerrainLimit
		}
		current := heap.Pop(&search.open).(*terrainVisit)
		if current.discarded {
			continue
		}
		if current.key.leg == len(legs) {
			return search.path(current), nil
		}
		search.expand(current)
	}
	if search.limited {
		return nil, errTerrainLimit
	}
	if search.missing {
		return nil, errTerrainGap
	}
	return nil, errTerrainLimit
}

func (s *terrainSearch) expand(current *terrainVisit) {
	leg := s.legs[current.key.leg]
	if current.key.cell == (cell{}) || leg.distance(current.position, leg.end) <= 2*leg.step {
		s.enqueue(current, leg.end, terrainKey{leg: current.key.leg + 1}, leg)
	}
	for _, direction := range neighbors {
		next := cell{current.key.x + direction.x, current.key.y + direction.y}
		to := leg.point(next)
		if leg.area.intersects(segmentBounds(to, to)) {
			s.enqueue(current, to, terrainKey{leg: current.key.leg, cell: next}, leg)
		}
	}
}

func (s *terrainSearch) enqueue(current *terrainVisit, to point, key terrainKey, leg routeLeg) {
	if firstCollision(current.position, to, leg.zones) != nil {
		return
	}
	band, err := s.check.edge(current.position, to, current.band)
	if err != nil || !band.fits() {
		s.missing = s.missing || errors.Is(err, errTerrainGap)
		s.limited = s.limited || errors.Is(err, errTerrainLimit)
		return
	}
	distance := current.distance + Haversine(current.position, to)
	labels := s.labels[key]
	for _, other := range labels {
		if dominates(other.distance, other.band, distance, band) {
			return
		}
	}
	labels = slices.DeleteFunc(labels, func(other *terrainVisit) bool {
		if dominates(distance, band, other.distance, other.band) {
			other.discarded = true
		}
		return other.discarded
	})
	remaining := leg.remainingMeters
	if key.leg == current.key.leg {
		remaining += Haversine(to, leg.end)
	}
	next := &terrainVisit{key: key, position: to, band: band, distance: distance, priority: distance + remaining, previous: current}
	s.labels[key] = append(labels, next)
	heap.Push(&s.open, next)
}

func dominates(distance float64, band altitudeRange, otherDistance float64, other altitudeRange) bool {
	return distance <= otherDistance && band.low <= other.low && band.high >= other.high
}

func (s *terrainSearch) path(end *terrainVisit) []point {
	var visits []*terrainVisit
	for current := end; current != nil; current = current.previous {
		visits = append(visits, current)
	}
	slices.Reverse(visits)
	path := []point{visits[0].position}
	// A shortcut must still support the chosen altitude and preserve the leg's required endpoint.
	band := end.band
	if altitude := band.low; !math.IsInf(altitude, 0) {
		band = altitudeRange{altitude, altitude}
	}
	start := 0
	for finish := 1; finish < len(visits); finish++ {
		if visits[finish].key.leg == visits[finish-1].key.leg {
			continue
		}
		leg := s.legs[visits[start].key.leg]
		for anchor, next := start, start+1; next <= finish; next++ {
			a, b := visits[anchor].position, visits[next].position
			if next > anchor+1 {
				candidate, err := s.check.edge(a, b, band)
				if err != nil || !candidate.fits() || firstCollision(a, b, leg.zones) != nil {
					anchor = next - 1
					path = append(path, visits[anchor].position)
				}
			}
		}
		if path[len(path)-1] != visits[finish].position {
			path = append(path, visits[finish].position)
		}
		start = finish
	}
	return path
}
