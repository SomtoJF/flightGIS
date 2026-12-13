package airspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

const (
	maxArcSagittaMeters = 0.5
	// Published endpoints can differ from a projected arc or referenced coastline
	// by the source coordinate precision. Check joins before connecting them.
	maxLinearJoinMeters    = 5
	maxCoastlineJoinMeters = 250
)

func aixmGeometry(tx *gorm.DB, surface aixmSurface, borders map[string]aixmCurve) (json.RawMessage, error) {
	if surface.CRS != epsg4326 || len(surface.Patches) == 0 {
		return nil, errors.New("airspace has no EPSG:4326 polygon patches")
	}
	polygons := make([][][]point, 0, len(surface.Patches))
	for _, patch := range surface.Patches {
		exterior, err := aixmPatchRing(tx, patch.Exterior, borders)
		if err != nil {
			return nil, err
		}
		rings := [][]point{exterior}
		for _, hole := range patch.Holes {
			points, err := aixmPatchRing(tx, hole, borders)
			if err != nil {
				return nil, err
			}
			rings = append(rings, points)
		}
		polygons = append(polygons, rings)
	}
	return json.Marshal(struct {
		Type        string      `json:"type"`
		Coordinates [][][]point `json:"coordinates"`
	}{"MultiPolygon", polygons})
}

func aixmPatchRing(tx *gorm.DB, rings aixmRings, borders map[string]aixmCurve) ([]point, error) {
	if len(rings.Curved.Members) > 0 {
		return aixmRingPoints(tx, rings.Curved, borders)
	}
	points, err := aixmCoordinates(rings.Linear.Positions, rings.Linear.PositionList)
	if err != nil {
		return nil, err
	}
	if len(points) < 4 || points[0] != points[len(points)-1] {
		return nil, errors.New("invalid AIXM linear ring")
	}
	return points, nil
}

type aixmRingPart struct {
	points []point
	border bool
	radius float64
}

func aixmRingPoints(tx *gorm.DB, ring aixmRing, borders map[string]aixmCurve) ([]point, error) {
	var parts []aixmRingPart
	for _, member := range ring.Members {
		curve := member.Curve
		if member.Href != "" {
			var found bool
			curve, found = borders[member.Href]
			if !found || len(member.Curve.Segments.Items) != 0 || len(curve.Segments.Items) != 1 {
				return nil, fmt.Errorf("unresolved curve member %q", member.Href)
			}
		}
		if (curve.CRS != "" && curve.CRS != epsg4326) || len(curve.Segments.Items) == 0 {
			return nil, errors.New("invalid EPSG:4326 curve member")
		}
		for _, segment := range curve.Segments.Items {
			vertices, err := aixmSegmentPoints(tx, segment)
			if err != nil {
				return nil, err
			}
			part := aixmRingPart{points: vertices, border: member.Href != ""}
			if segment.XMLName.Local == "ArcByCenterPoint" {
				// Radius and angle were already validated by aixmSegmentPoints.
				part.radius, _ = radiusMeters(segment.Radius)
			}
			parts = append(parts, part)
		}
	}
	if err := trimReferencedBorders(tx, parts); err != nil {
		return nil, err
	}
	return closeAIXMRing(parts)
}

func trimReferencedBorders(tx *gorm.DB, parts []aixmRingPart) error {
	for i, part := range parts {
		if !part.border {
			continue
		}
		previous := parts[(i+len(parts)-1)%len(parts)]
		next := parts[(i+1)%len(parts)]
		if previous.border || next.border {
			return errors.New("referenced border needs published start and end anchors")
		}
		points, err := trimAIXMBorder(tx, part.points, previous.points[len(previous.points)-1], next.points[0])
		if err != nil {
			return err
		}
		parts[i].points = points
	}
	return nil
}

func trimAIXMBorder(tx *gorm.DB, points []point, start, end point) ([]point, error) {
	line, err := encodeLine(points)
	if err != nil {
		return nil, err
	}
	var result string
	err = tx.Raw(`WITH border AS (SELECT ST_GeomFromGeoJSON(?) AS geom),
		anchors AS (
			SELECT geom, ST_LineLocatePoint(geom, ST_SetSRID(ST_MakePoint(?,?),4326)) AS a,
				ST_LineLocatePoint(geom, ST_SetSRID(ST_MakePoint(?,?),4326)) AS b FROM border
		)
		SELECT ST_AsGeoJSON(CASE WHEN a <= b THEN ST_LineSubstring(geom,a,b)
			ELSE ST_Reverse(ST_LineSubstring(geom,b,a)) END, 15) FROM anchors`,
		line, start[0], start[1], end[0], end[1]).Row().Scan(&result)
	if err != nil {
		return nil, err
	}
	return decodeLine(result)
}

func closeAIXMRing(parts []aixmRingPart) ([]point, error) {
	var ring []point
	for i, part := range parts {
		previous := parts[(i+len(parts)-1)%len(parts)]
		before, after := previous.points[len(previous.points)-1], part.points[0]
		tolerance := aixmJoinTolerance(previous, part)
		if gap := Haversine(before, after); gap > tolerance {
			return nil, fmt.Errorf("AIXM ring segments are %.1f m apart", gap)
		}
		// Use the explicit line endpoint at an arc or coastline join.
		join := after
		if part.radius > 0 || part.border {
			join = before
		}
		ring = appendDistinctVertex(ring, join)
		for _, vertex := range part.points[1 : len(part.points)-1] {
			ring = appendDistinctVertex(ring, vertex)
		}
	}
	if len(ring) < 3 {
		return nil, errors.New("AIXM ring has too few vertices")
	}
	return appendDistinctVertex(ring, ring[0]), nil
}

func aixmJoinTolerance(previous, next aixmRingPart) float64 {
	if radius := max(previous.radius, next.radius); radius > 0 {
		// The explicit anchor and projected arc can disagree at the source.
		return 75 + 0.02*radius
	}
	if previous.border || next.border {
		return maxCoastlineJoinMeters
	}
	return maxLinearJoinMeters
}

func appendDistinctVertex(points []point, vertex point) []point {
	if len(points) == 0 || vertex != points[len(points)-1] {
		return append(points, vertex)
	}
	return points
}

func aixmSegmentPoints(tx *gorm.DB, s aixmSegment) ([]point, error) {
	positions := s.Points
	if len(s.Positions) > 0 {
		if len(positions) > 0 {
			return nil, errors.New("AIXM segment mixes position formats")
		}
		positions = s.Positions
	}
	points, err := aixmCoordinates(positions, s.PositionList)
	if err != nil {
		return nil, err
	}
	switch s.XMLName.Local {
	case "GeodesicString", "LineStringSegment":
		if len(points) < 2 {
			return nil, errors.New("AIXM line has fewer than two vertices")
		}
		if s.XMLName.Local == "GeodesicString" && hasLongGeodesic(points) {
			return segmentizeGeodesic(tx, points)
		}
		return points, nil
	case "ArcByCenterPoint", "CircleByCenterPoint":
		if len(points) != 1 {
			return nil, errors.New("AIXM arc requires one center")
		}
		return projectAIXMArc(tx, s, points[0])
	default:
		return nil, fmt.Errorf("unsupported AIXM segment %s", s.XMLName.Local)
	}
}

func aixmCoordinates(positions []aixmPosition, list aixmPosition) ([]point, error) {
	if list.Value != "" {
		fields := strings.Fields(list.Value)
		if len(positions) > 0 || len(fields)%2 != 0 {
			return nil, errors.New("invalid AIXM position list")
		}
		for i := 0; i < len(fields); i += 2 {
			positions = append(positions, aixmPosition{CRS: list.CRS, Value: fields[i] + " " + fields[i+1]})
		}
	}
	points := make([]point, 0, len(positions))
	for _, position := range positions {
		vertex, err := parseAIXMPosition(position)
		if err != nil {
			return nil, err
		}
		points = append(points, vertex)
	}
	return points, nil
}

func hasLongGeodesic(points []point) bool {
	for i := 1; i < len(points); i++ {
		if Haversine(points[i-1], points[i]) > 1000 {
			return true
		}
	}
	return false
}

func encodeLine(points []point) (string, error) {
	geometry, err := json.Marshal(struct {
		Type        string  `json:"type"`
		Coordinates []point `json:"coordinates"`
	}{"LineString", points})
	return string(geometry), err
}

func decodeLine(result string) ([]point, error) {
	var line struct{ Coordinates []point }
	if err := json.Unmarshal([]byte(result), &line); err != nil {
		return nil, err
	}
	if len(line.Coordinates) < 2 {
		return nil, errors.New("AIXM line has fewer than two vertices")
	}
	return line.Coordinates, nil
}

func segmentizeGeodesic(tx *gorm.DB, points []point) ([]point, error) {
	geometry, err := encodeLine(points)
	if err != nil {
		return nil, err
	}
	var result string
	err = tx.Raw(`SELECT ST_AsGeoJSON(ST_Segmentize(ST_GeomFromGeoJSON(?)::geography, 1000)::geometry, 15)`, geometry).Row().Scan(&result)
	if err != nil {
		return nil, err
	}
	return decodeLine(result)
}

func projectAIXMArc(tx *gorm.DB, s aixmSegment, center point) ([]point, error) {
	distance, err := radiusMeters(s.Radius)
	if err != nil {
		return nil, err
	}
	start, sweep, err := aixmArcAngles(s)
	if err != nil {
		return nil, err
	}
	step := 2 * math.Acos(1-min(maxArcSagittaMeters/distance, 1)) * 180 / math.Pi
	count := max(1, int(math.Ceil(math.Abs(sweep)/min(step, 10))))
	var result string
	err = tx.Raw(`SELECT json_agg(json_build_array(ST_X(p), ST_Y(p)) ORDER BY i)::text
		FROM generate_series(0, ?::int) AS samples(i)
		CROSS JOIN LATERAL (
			SELECT ST_Project(ST_SetSRID(ST_MakePoint(?,?),4326)::geography,
				?::float8, radians(? + ? * i / ?::float8))::geometry AS p
		) projected`, count, center[0], center[1], distance, start, sweep, count).Row().Scan(&result)
	if err != nil {
		return nil, err
	}
	var points []point
	err = json.Unmarshal([]byte(result), &points)
	return points, err
}

func radiusMeters(radius aixmMeasure) (float64, error) {
	distance, err := strconv.ParseFloat(radius.Value, 64)
	if err != nil || !(distance > 0 && distance <= 1000000) {
		return 0, fmt.Errorf("invalid AIXM radius %q", radius.Value)
	}
	switch radius.Unit {
	case "m":
		return distance, nil
	case "[nmi_i]":
		return distance * 1852, nil
	case "[ft_i]":
		return distance * 0.3048, nil
	default:
		return 0, fmt.Errorf("unsupported radius unit %q", radius.Unit)
	}
}

func aixmArcAngles(s aixmSegment) (float64, float64, error) {
	if s.XMLName.Local == "CircleByCenterPoint" {
		return 0, 360, nil
	}
	start, startErr := strconv.ParseFloat(s.Start.Value, 64)
	end, endErr := strconv.ParseFloat(s.End.Value, 64)
	sweep := end - start
	if s.Start.Unit != "deg" || s.End.Unit != "deg" || startErr != nil || endErr != nil ||
		!(math.Abs(start) <= 720 && math.Abs(end) <= 720 && math.Abs(sweep) > 0 && math.Abs(sweep) < 360) {
		return 0, 0, errors.New("invalid AIXM arc angles")
	}
	// EPSG:4326 AIXM angles are bearings from true north. Keep the signed sweep.
	return start, sweep, nil
}
