package airspace

import (
	"container/heap"
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"

	"github.com/somtoJF/flightGIS/internal/model"
)

const searchMargin = 50_000.0
const metersPerDegree = 111_195.0

type bounds struct{ minX, minY, maxX, maxY float64 }

func segmentBounds(a, b point) bounds {
	return bounds{min(a[0], b[0]), min(a[1], b[1]), max(a[0], b[0]), max(a[1], b[1])}
}

func (b bounds) include(p point) bounds {
	return bounds{min(b.minX, p[0]), min(b.minY, p[1]), max(b.maxX, p[0]), max(b.maxY, p[1])}
}

func (b bounds) intersects(other bounds) bool {
	return b.minX <= other.maxX && other.minX <= b.maxX && b.minY <= other.maxY && other.minY <= b.maxY
}

func (b bounds) pad(meters float64) bounds {
	y := meters / 110_000
	latitude := min(89.999, max(math.Abs(b.minY-y), math.Abs(b.maxY+y)))
	x := y / math.Cos(latitude*math.Pi/180)
	return bounds{max(-180, b.minX-x), max(-90, b.minY-y), min(180, b.maxX+x), min(90, b.maxY+y)}
}

func routeEnvelope(points []RequiredPoint, padding float64) bounds {
	first := points[0].Coordinates
	result := segmentBounds(point{first.Lng, first.Lat}, point{first.Lng, first.Lat})
	for _, item := range points[1:] {
		result = result.include(point{item.Coordinates.Lng, item.Coordinates.Lat})
	}
	return result.pad(padding)
}

type boundedPolygon struct {
	bounds
	rings polygon
}

func (z *zone) prepare() error {
	raw, err := ParseArea(z.Geometry)
	if err != nil {
		return err
	}
	var geometry struct{ Coordinates []polygon }
	if len(raw) == 0 || json.Unmarshal(raw, &geometry) != nil {
		return errors.New("keep-out zone has no polygon")
	}
	for _, rings := range geometry.Coordinates {
		outer := rings[0]
		b := segmentBounds(outer[0], outer[0])
		for _, p := range outer[1:] {
			b = b.include(p)
		}
		z.parts = append(z.parts, boundedPolygon{b, rings})
	}
	return nil
}

func (z zone) near(a, b point, meters float64) bool {
	area := segmentBounds(a, b).pad(meters)
	for _, part := range z.parts {
		if part.bounds.intersects(area) {
			return true
		}
	}
	return false
}

func (z zone) hits(a, b point) bool {
	area := segmentBounds(a, b)
	for _, part := range z.parts {
		if part.bounds.intersects(area) && part.hits(a, b, area) {
			return true
		}
	}
	return false
}

func (p boundedPolygon) hits(a, b point, area bounds) bool {
	inside := false
	for _, ring := range p.rings {
		for j := 1; j < len(ring); j++ {
			c, d := ring[j-1], ring[j]
			if area.intersects(segmentBounds(c, d)) && segmentsTouch(a, b, c, d) {
				return true
			}
			if (c[1] > a[1]) != (d[1] > a[1]) && a[0] < c[0]+(d[0]-c[0])*(a[1]-c[1])/(d[1]-c[1]) {
				inside = !inside
			}
		}
	}
	return inside
}

// Call only after bounding boxes intersect. Collinear overlap and touching edges are blocked.
func segmentsTouch(a, b, c, d point) bool {
	cross := func(p, q, r point) float64 {
		return (q[0]-p[0])*(r[1]-p[1]) - (q[1]-p[1])*(r[0]-p[0])
	}
	straddles := func(left, right float64) bool {
		return min(left, right) <= 0 && max(left, right) >= 0
	}
	return straddles(cross(a, b, c), cross(a, b, d)) && straddles(cross(c, d, a), cross(c, d, b))
}

func firstCollision(a, b point, zones []zone) *model.KeepOutZone {
	for i := range zones {
		if zones[i].hits(a, b) {
			return &zones[i].KeepOutZone
		}
	}
	return nil
}

type cell struct{ x, y int }

type grid struct {
	start, end   point
	scaleX, step float64
	area         bounds
}

func (g grid) point(c cell) point {
	return point{g.start[0] + float64(c.x)*g.step/g.scaleX, g.start[1] + float64(c.y)*g.step/metersPerDegree}
}

func (g grid) distance(a, b point) float64 {
	return math.Hypot((a[0]-b[0])*g.scaleX, (a[1]-b[1])*metersPerDegree)
}

var neighbors = [...]cell{{1, 0}, {0, 1}, {-1, 0}, {0, -1}, {1, 1}, {-1, 1}, {-1, -1}, {1, -1}}

type visit struct {
	cell           cell
	cost, priority float64
}

type frontier []visit

func (q frontier) Len() int           { return len(q) }
func (q frontier) Less(i, j int) bool { return q[i].priority < q[j].priority }
func (q frontier) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *frontier) Push(value any)    { *q = append(*q, value.(visit)) }
func (q *frontier) Pop() any {
	last := len(*q) - 1
	value := (*q)[last]
	*q = (*q)[:last]
	return value
}

func searchGrid(ctx context.Context, start, end point, zones []zone) []point {
	g, ok := legGrid(start, end)
	if !ok {
		return nil
	}
	return g.find(ctx, g.localZones(zones))
}

func legGrid(start, end point) (grid, bool) {
	if math.Abs(start[0]-end[0]) > 180 || math.Abs(start[1]+end[1]) >= 178 {
		return grid{}, false
	}
	g := grid{start: start, end: end, area: segmentBounds(start, end).pad(searchMargin - 2000)}
	g.scaleX = metersPerDegree * math.Cos((start[1]+end[1])*math.Pi/360)
	width := (g.area.maxX - g.area.minX) * g.scaleX
	height := (g.area.maxY - g.area.minY) * metersPerDegree
	g.step = max(500, math.Sqrt(width*height/26000))
	return g, true
}

type routeLeg struct {
	grid
	zones           []zone
	remainingMeters float64
}

func routeLegs(points []point, zones []zone) []routeLeg {
	var legs []routeLeg
	for i := 1; i < len(points); i++ {
		if points[i-1] == points[i] {
			continue
		}
		g, ok := legGrid(points[i-1], points[i])
		if !ok {
			return nil
		}
		legs = append(legs, routeLeg{grid: g, zones: g.localZones(zones)})
	}
	for i := len(legs) - 2; i >= 0; i-- {
		next := legs[i+1]
		legs[i].remainingMeters = next.remainingMeters + Haversine(next.start, next.end)
	}
	return legs
}

func (g grid) localZones(zones []zone) []zone {
	legZones := make([]zone, 0, len(zones))
	for _, item := range zones {
		if item.near(point{g.area.minX, g.area.minY}, point{g.area.maxX, g.area.maxY}, 0) {
			legZones = append(legZones, item)
		}
	}
	return legZones
}

func (g grid) find(ctx context.Context, zones []zone) []point {
	origin := cell{}
	open := frontier{{cell: origin}}
	costs := map[cell]float64{origin: 0}
	cameFrom := make(map[cell]cell)
	for popped := 0; len(open) > 0 && popped < 45_000; popped++ {
		if popped%128 == 0 && ctx.Err() != nil {
			return nil
		}
		current := heap.Pop(&open).(visit)
		if current.cost > costs[current.cell] {
			continue
		}
		from := g.point(current.cell)
		if g.distance(from, g.end) <= 2*g.step && firstCollision(from, g.end, zones) == nil {
			path := []point{g.end, from}
			for at := current.cell; at != origin; {
				at = cameFrom[at]
				path = append(path, g.point(at))
			}
			slices.Reverse(path)
			return simplify(path, zones)
		}
		for _, direction := range neighbors {
			next := cell{current.cell.x + direction.x, current.cell.y + direction.y}
			to := g.point(next)
			cost := current.cost + g.distance(from, to)
			best, seen := costs[next]
			if (seen && best <= cost) || !g.area.intersects(segmentBounds(to, to)) || firstCollision(from, to, zones) != nil {
				continue
			}
			costs[next], cameFrom[next] = cost, current.cell
			heap.Push(&open, visit{next, cost, cost + g.distance(to, g.end)})
		}
	}
	return nil
}

func simplify(path []point, zones []zone) []point {
	result := []point{path[0]}
	for i := 2; i < len(path); i++ {
		if firstCollision(result[len(result)-1], path[i], zones) != nil {
			result = append(result, path[i-1])
		}
	}
	return append(result, path[len(path)-1])
}
