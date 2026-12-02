package airspace

import (
	"encoding/json"
	"errors"
)

type point = [2]float64
type polygon = [][]point

// ParseArea normalizes a GeoJSON area or feature collection to a MultiPolygon.
func ParseArea(raw json.RawMessage) (json.RawMessage, error) {
	var polygons []polygon
	if err := collectPolygons(raw, &polygons); err != nil {
		return nil, err
	}
	if len(polygons) == 0 {
		return nil, nil
	}
	return json.Marshal(struct {
		Type        string    `json:"type"`
		Coordinates []polygon `json:"coordinates"`
	}{"MultiPolygon", polygons})
}

func collectPolygons(raw json.RawMessage, polygons *[]polygon) error {
	var area struct {
		Type        string            `json:"type"`
		Features    []json.RawMessage `json:"features"`
		Geometry    json.RawMessage   `json:"geometry"`
		Coordinates json.RawMessage   `json:"coordinates"`
	}
	if err := json.Unmarshal(raw, &area); err != nil {
		return err
	}
	switch area.Type {
	case "FeatureCollection":
		for _, feature := range area.Features {
			if err := collectPolygons(feature, polygons); err != nil {
				return err
			}
		}
	case "Feature":
		return collectPolygons(area.Geometry, polygons)
	case "Polygon", "MultiPolygon":
		var rawPolygons [][][][]float64
		if area.Type == "Polygon" {
			rawPolygons = make([][][][]float64, 1)
			if err := json.Unmarshal(area.Coordinates, &rawPolygons[0]); err != nil {
				return err
			}
		} else if err := json.Unmarshal(area.Coordinates, &rawPolygons); err != nil {
			return err
		}
		for _, rawPolygon := range rawPolygons {
			normalized, err := decodePolygon(rawPolygon)
			if err != nil {
				return err
			}
			*polygons = append(*polygons, normalized)
		}
	}
	return nil
}

func decodePolygon(raw [][][]float64) (polygon, error) {
	if len(raw) == 0 {
		return nil, errors.New("area contains an empty polygon")
	}
	area := make(polygon, 0, len(raw))
	for _, rawRing := range raw {
		ring := make([]point, 0, len(rawRing))
		for _, p := range rawRing {
			if (len(p) != 2 && len(p) != 3) || p[0] < -180 || p[0] > 180 || p[1] < -90 || p[1] > 90 {
				return nil, errors.New("area coordinates must be WGS84")
			}
			ring = append(ring, point{p[0], p[1]})
		}
		if len(ring) < 4 || ring[0] != ring[len(ring)-1] {
			return nil, errors.New("area contains an invalid ring")
		}
		area = append(area, ring)
	}
	return area, nil
}
