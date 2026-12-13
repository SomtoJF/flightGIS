package airspace

import (
	"context"
	"errors"
	"math"
	"slices"

	"github.com/somtoJF/flightGIS/internal/model"
)

const (
	terrainSourceName  = "Copernicus DEM GLO-30"
	terrainHalfWidth   = 15.0
	terrainPieceMeters = 240.0
	terrainReadBudget  = 90_000
	feetPerMeter       = 1 / 0.3048
)

var (
	errTerrainGap         = errors.New("terrain coverage gap")
	errTerrainLimit       = errors.New("terrain search limit")
	errTerrainUnavailable = errors.New("terrain source unavailable")
)

type TerrainExtrema struct {
	LowMeters, HighMeters float64
	LowPoint, HighPoint   [2]float64
}

type TerrainSource interface {
	// Extrema includes every raster cell touching the segment corridor.
	Extrema(ctx context.Context, a, b [2]float64, halfWidthMeters float64) (TerrainExtrema, error)
}

type altitudeRange struct {
	low, high float64
}

func (r altitudeRange) intersect(other altitudeRange) altitudeRange {
	return altitudeRange{max(r.low, other.low), min(r.high, other.high)}
}

func (r altitudeRange) fits() bool { return r.low <= r.high }

var anyAltitude = altitudeRange{math.Inf(-1), math.Inf(1)}

type terrainEdge struct{ a, b point }

type terrainRead struct {
	extrema TerrainExtrema
	err     error
}

type terrainCheck struct {
	ctx     context.Context
	source  TerrainSource
	options model.RouteOptions
	reads   map[terrainEdge]terrainRead
}

func newTerrainCheck(ctx context.Context, source TerrainSource, options model.RouteOptions) *terrainCheck {
	return &terrainCheck{ctx: ctx, source: source, options: options, reads: make(map[terrainEdge]terrainRead)}
}

func (c *terrainCheck) read(a, b point) terrainRead {
	if c.ctx.Err() != nil {
		return terrainRead{err: errTerrainLimit}
	}
	key := terrainEdge{a, b}
	if b[0] < a[0] || (a[0] == b[0] && b[1] < a[1]) {
		key = terrainEdge{b, a}
	}
	if read, ok := c.reads[key]; ok {
		return read
	}
	if len(c.reads) >= terrainReadBudget {
		return terrainRead{err: errTerrainLimit}
	}
	extrema, err := c.source.Extrema(c.ctx, key.a, key.b, terrainHalfWidth)
	if c.ctx.Err() != nil {
		err = errTerrainLimit
	} else if err != nil && !errors.Is(err, errTerrainUnavailable) {
		err = errTerrainGap
	}
	read := terrainRead{extrema, err}
	c.reads[key] = read
	return read
}

func (c *terrainCheck) band(e TerrainExtrema) altitudeRange {
	if c.options.AltitudeFt != nil {
		if *c.options.AltitudeFt < c.options.TerrainClearanceFt() {
			return altitudeRange{1, 0}
		}
		return anyAltitude
	}
	_, ceiling := altitudeBand(c.options)
	return altitudeRange{e.HighMeters*feetPerMeter + c.options.TerrainClearanceFt(), e.LowMeters*feetPerMeter + ceiling}
}

type terrainPiece struct {
	distance float64
	terrainRead
}

func (c *terrainCheck) pieces(a, b point, visit func(terrainPiece) bool) {
	distance := Haversine(a, b)
	count := max(1, int(math.Ceil(distance/terrainPieceMeters)))
	from := a
	for i := 1; i <= count; i++ {
		to := interpolateTerrain(a, b, float64(i)/float64(count))
		if !visit(terrainPiece{distance * float64(i) / float64(count), c.read(from, to)}) {
			return
		}
		from = to
	}
}

// The DEM follows the same straight lon/lat geometry sent to PostGIS and the map.
func interpolateTerrain(a, b point, fraction float64) point {
	if fraction == 1 {
		return b
	}
	return point{a[0] + (b[0]-a[0])*fraction, a[1] + (b[1]-a[1])*fraction}
}

func (c *terrainCheck) edge(a, b point, band altitudeRange) (altitudeRange, error) {
	if math.Abs(a[0]-b[0]) > 180 {
		return band, errTerrainLimit
	}
	var err error
	c.pieces(a, b, func(piece terrainPiece) bool {
		err = piece.err
		if err == nil {
			band = band.intersect(c.band(piece.extrema))
		}
		return err == nil && band.fits()
	})
	return band, err
}

type terrainLine struct {
	band     altitudeRange
	err      error
	missing  bool
	samples  []model.RouteTerrainSample
	blockers []model.RouteDetourReason
}

func (c *terrainCheck) line(path []point) terrainLine {
	line := terrainLine{band: anyAltitude}
	var distance float64
	var lowPoint, highPoint point
	for i := 1; i < len(path); i++ {
		a, b := path[i-1], path[i]
		if math.Abs(a[0]-b[0]) > 180 {
			line.err = errTerrainLimit
			break
		}
		from := distance
		c.pieces(a, b, func(piece terrainPiece) bool {
			to := distance + piece.distance
			sample := model.RouteTerrainSample{FromMeters: from, ToMeters: to}
			from = to
			if piece.err != nil {
				line.missing = line.missing || errors.Is(piece.err, errTerrainGap)
				line.samples = append(line.samples, sample)
				if line.err == nil || errors.Is(piece.err, errTerrainLimit) {
					line.err = piece.err
				}
				return !terrainCheckStopped(piece.err)
			}
			low, high := piece.extrema.LowMeters*feetPerMeter, piece.extrema.HighMeters*feetPerMeter
			sample.SurfaceMinFt, sample.SurfaceMaxFt = &low, &high
			line.samples = append(line.samples, sample)
			band := c.band(piece.extrema)
			if band.low > line.band.low {
				highPoint = piece.extrema.HighPoint
			}
			if band.high < line.band.high {
				lowPoint = piece.extrema.LowPoint
			}
			line.band = line.band.intersect(band)
			return true
		})
		distance += Haversine(a, b)
		if terrainCheckStopped(line.err) {
			break
		}
	}
	if !line.band.fits() && c.options.AltitudeFt == nil {
		line.blockers = []model.RouteDetourReason{
			{Kind: "terrain_high", Name: "High terrain on the direct route", Coordinates: highPoint},
			{Kind: "terrain_low", Name: "Low terrain on the direct route", Coordinates: lowPoint},
		}
	}
	return line
}

func terrainCheckStopped(err error) bool {
	return errors.Is(err, errTerrainLimit) || errors.Is(err, errTerrainUnavailable)
}

func (c *terrainCheck) profile(line terrainLine, start point, status, detail string) *model.RouteTerrain {
	profile := &model.RouteTerrain{
		Status: status, Coverage: "covered", Source: terrainSourceName, Detail: detail, Mode: "automatic_cruise",
		ClimbPerformance: "unchecked", MinTerrainClearanceFt: c.options.TerrainClearanceFt(),
		CorridorHalfWidthMeters: terrainHalfWidth, Samples: line.samples,
	}
	if c.options.AltitudeFt != nil {
		profile.Mode = "fixed_agl"
	}
	if status != "checked" {
		switch {
		case line.missing || status == "coverage_gap":
			profile.Coverage = "gap"
		case line.err != nil:
			profile.Coverage = "unchecked"
		}
		return profile
	}
	if c.options.AltitudeFt == nil {
		cruise := line.band.low
		profile.CruiseElevationFt = &cruise
		if ground, err := c.source.Extrema(c.ctx, start, start, 0); err == nil {
			height := cruise - ground.HighMeters*feetPerMeter
			profile.HeightAboveTakeoffFt = &height
		}
	}
	tightest := math.Inf(1)
	for i := range profile.Samples {
		sample := &profile.Samples[i]
		if profile.CruiseElevationFt != nil {
			sample.FlightMinFt, sample.FlightMaxFt = profile.CruiseElevationFt, profile.CruiseElevationFt
			tightest = min(tightest, *profile.CruiseElevationFt-*sample.SurfaceMaxFt)
		} else {
			low, high := *sample.SurfaceMinFt+*c.options.AltitudeFt, *sample.SurfaceMaxFt+*c.options.AltitudeFt
			sample.FlightMinFt, sample.FlightMaxFt = &low, &high
			tightest = *c.options.AltitudeFt
		}
	}
	profile.TightestClearanceFt = &tightest
	return profile
}

func attachTerrain(route *model.FlightRoute, profile *model.RouteTerrain, reasons []model.RouteDetourReason) {
	route.Terrain = profile
	route.DetourReasons = append(route.DetourReasons, reasons...)
	if route.Coverage == nil {
		return
	}
	if profile.Status == "checked" {
		route.Coverage.Unchecked = slices.DeleteFunc(route.Coverage.Unchecked, func(check string) bool { return check == "terrain" })
	}
	route.Coverage.Unchecked = append(route.Coverage.Unchecked, "aircraft climb performance")
}

type unavailableDEM struct{}

func (unavailableDEM) Extrema(context.Context, [2]float64, [2]float64, float64) (TerrainExtrema, error) {
	return TerrainExtrema{}, errTerrainUnavailable
}
