package airspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
	"github.com/somtoJF/flightGIS/internal/weather"
	"gorm.io/gorm"
)

const directLabel = "Direct preview · airspace and weather unchecked."

type Planner struct {
	DB      *gorm.DB
	Weather weather.Provider
}

type RequiredPoint struct {
	Name        string
	Coordinates model.Coordinates
}

type AvoidArea struct {
	ID           string
	Location     model.Location
	Geometry     json.RawMessage
	RadiusMeters *float64
}

type Request struct {
	Points  []RequiredPoint
	Avoid   []AvoidArea
	Options model.RouteOptions
}

type zone struct {
	model.KeepOutZone
	Unresolved bool
	parts      []boundedPolygon
}

func (p Planner) Compute(ctx context.Context, request Request) (*model.FlightRoute, error) {
	if len(request.Points) < 2 {
		return nil, errors.New("a route requires at least two points")
	}
	direct := make([]point, 0, len(request.Points))
	for _, required := range request.Points {
		direct = append(direct, point{required.Coordinates.Lng, required.Coordinates.Lat})
	}
	if request.Options.Preview || !recreational(request.Options.Profile) {
		coverage := coverageFor(request.Options, "unchecked")
		label := "Direct preview · requested preview."
		if !recreational(request.Options.Profile) {
			label = "Direct preview · operation profile unsupported."
		}
		return routeResult(direct, "preview", label, "", &coverage, nil), nil
	}
	if p.DB == nil {
		result := unavailable(direct, request)
		if request.Options.WeatherAware {
			return p.applyWeather(ctx, request, result, nil, false)
		}
		return result, nil
	}

	airspaceCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var result *model.FlightRoute
	var zones []zone
	err := p.DB.WithContext(airspaceCtx).Transaction(func(tx *gorm.DB) error {
		var err error
		zones, err = loadZones(tx, request)
		if err != nil {
			return err
		}
		result, err = plan(tx, request, direct, zones)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		var input *AvoidError
		if errors.As(err, &input) {
			return nil, err
		}
		result = unavailable(direct, request)
		if request.Options.WeatherAware {
			checked, weatherErr := p.applyWeather(ctx, request, result, nil, false)
			if weatherErr != nil {
				return nil, weatherErr
			}
			return checked, err
		}
		return result, err
	}
	if request.Options.WeatherAware {
		return p.applyWeather(ctx, request, result, zones, true)
	}
	return result, nil
}

func recreational(profile string) bool {
	return profile == "" || strings.EqualFold(profile, "recreational")
}

func unavailable(direct []point, request Request) *model.FlightRoute {
	coverage := coverageFor(request.Options, "unavailable")
	if len(request.Avoid) > 0 {
		return routeResult(nil, "unavailable", "Draft unavailable · keep-out checks unavailable.", "", &coverage, nil)
	}
	return routeResult(direct, "preview", directLabel, "", &coverage, nil)
}

func plan(tx *gorm.DB, request Request, direct []point, zones []zone) (*model.FlightRoute, error) {
	relevant := make(map[string]bool)
	markBlockers(direct, zones, relevant)
	for index, p := range direct {
		if blocker := firstCollision(p, p, zones); blocker != nil {
			relevant[blocker.ID] = true
			return checkedResult(tx, nil, []point{p}, request, zones, relevant, "conflict",
				"Route conflict · required point inside a keep-out zone.",
				fmt.Sprintf("%s intersects %s.", request.Points[index].Name, blocker.Name))
		}
	}

	final := direct[:1:1]
	for i := 1; i < len(direct); i++ {
		from, to := direct[i-1], direct[i]
		if from == to {
			continue
		}
		if firstCollision(from, to, zones) == nil {
			final = append(final, to)
			continue
		}
		detour := searchGrid(tx.Statement.Context, from, to, zones)
		if len(detour) < 2 {
			return checkedResult(tx, nil, direct, request, zones, relevant, "search_limit",
				"No draft found within the route search limits.", "")
		}
		final = append(final, detour[1:]...)
	}
	if len(final) < 2 {
		return nil, errors.New("route points must include at least two distinct coordinates")
	}

	intersects, err := verifyRoute(tx, final, zones, relevant)
	if err != nil {
		return nil, err
	}
	if intersects {
		return checkedResult(tx, nil, direct, request, zones, relevant, "search_limit",
			"No verified draft found within the route search limits.", "")
	}
	return checkedResult(tx, final, final, request, zones, relevant, "draft", "Recreational draft · known keep-out zones checked.", "")
}

func markBlockers(path []point, zones []zone, relevant map[string]bool) {
	for i := range zones {
		for j := 1; j < len(path); j++ {
			if zones[i].hits(path[j-1], path[j]) {
				zones[i].DirectBlocker = true
				relevant[zones[i].ID] = true
				break
			}
		}
	}
}

func loadZones(tx *gorm.DB, request Request) ([]zone, error) {
	low, high := altitudeBand(request.Options)
	var rows []struct {
		ID, Name, Source, Geometry string
		Unresolved                 bool
	}
	// Keep zones from stale snapshots in the check and report freshness independently.
	const effective = `CASE WHEN ? > 0 THEN ST_Buffer(z.geom::geography, ?)::geometry ELSE z.geom END`
	envelope := routeEnvelope(request.Points, searchMargin+request.Options.ExtraClearanceMeters+10000)
	if err := tx.Raw(`SELECT z.id_external AS id, r.name, r.source,
		ST_AsGeoJSON(`+effective+`, 15) AS geometry, z.vertical_reference<>'AGL' AS unresolved
		FROM airspace_keep_out_zones z JOIN airspace_source_records r ON r.id=z.source_record_id
		WHERE z.deleted_at IS NULL AND r.deleted_at IS NULL AND z.geom && ST_MakeEnvelope(?,?,?,?,4326)
		AND (z.vertical_reference<>'AGL' OR (z.floor_ft<=? AND (z.ceiling_ft IS NULL OR z.ceiling_ft>=?)))
		ORDER BY z.id`, request.Options.ExtraClearanceMeters, request.Options.ExtraClearanceMeters,
		envelope.minX, envelope.minY, envelope.maxX, envelope.maxY, high, low).Scan(&rows).Error; err != nil {
		return nil, err
	}
	zones := make([]zone, 0, len(rows)+len(request.Avoid))
	for _, row := range rows {
		item := zone{KeepOutZone: model.KeepOutZone{ID: row.ID, Name: row.Name, Source: row.Source,
			Attribution: row.Source, Geometry: json.RawMessage(row.Geometry)}, Unresolved: row.Unresolved}
		if err := item.prepare(); err != nil {
			return nil, err
		}
		zones = append(zones, item)
	}
	for _, area := range request.Avoid {
		item, err := loadAvoid(tx, area, request.Options.ExtraClearanceMeters)
		if err != nil {
			return nil, err
		}
		zones = append(zones, item)
	}
	return zones, nil
}

type AvoidError struct{ Name string }

func (e *AvoidError) Error() string {
	return fmt.Sprintf("No usable boundary for %s. Choose another place or specify an explicit radius.", e.Name)
}

func loadAvoid(tx *gorm.DB, area AvoidArea, clearance float64) (zone, error) {
	location := area.Location
	var raw sql.NullString
	if area.RadiusMeters != nil {
		err := tx.Raw(`SELECT ST_AsGeoJSON(ST_Buffer(ST_SetSRID(ST_MakePoint(?,?),4326)::geography, ?, 'quad_segs=32')::geometry,15)`,
			location.Coordinates.Lng, location.Coordinates.Lat, *area.RadiusMeters+clearance).Row().Scan(&raw)
		if err != nil {
			return zone{}, err
		}
	} else {
		if len(area.Geometry) == 0 {
			return zone{}, &AvoidError{Name: location.LocationName}
		}
		err := tx.Raw(`SELECT CASE WHEN ST_IsValid(g) AND NOT ST_IsEmpty(g)
			THEN ST_AsGeoJSON(CASE WHEN ? > 0 THEN ST_Buffer(g::geography, ?)::geometry ELSE g END,15) END
			FROM (SELECT ST_SetSRID(ST_GeomFromGeoJSON(?),4326) AS g) area`, clearance, clearance, string(area.Geometry)).Row().Scan(&raw)
		if err != nil {
			return zone{}, err
		}
	}
	if !raw.Valid {
		return zone{}, &AvoidError{Name: location.LocationName}
	}
	item := zone{KeepOutZone: model.KeepOutZone{ID: area.ID, Name: location.LocationName,
		Source: "User avoid area", Attribution: location.Attribution, Geometry: json.RawMessage(raw.String)}}
	return item, item.prepare()
}

// Recheck the saved line against the same complete, effective geometries in PostGIS.
func verifyRoute(tx *gorm.DB, path []point, zones []zone, relevant map[string]bool) (bool, error) {
	if len(zones) == 0 {
		return false, nil
	}
	type zoneGeometry struct {
		ID       string          `json:"id"`
		Geometry json.RawMessage `json:"geometry"`
	}
	geometries := make([]zoneGeometry, 0, len(zones))
	for _, item := range zones {
		geometries = append(geometries, zoneGeometry{item.ID, item.Geometry})
	}
	raw, err := json.Marshal(geometries)
	if err != nil {
		return false, err
	}
	var checks []struct {
		ID                 string
		Intersects, Nearby bool
	}
	err = tx.Raw(`WITH path AS (SELECT ST_SetSRID(ST_GeomFromGeoJSON(?),4326) AS geom),
		zones AS (SELECT zone->>'id' AS id, ST_SetSRID(ST_GeomFromGeoJSON(zone->'geometry'),4326) AS geom
			FROM jsonb_array_elements(?::jsonb) AS zone)
		SELECT z.id, ST_Intersects(z.geom,p.geom) AS intersects,
		ST_DWithin(z.geom::geography,p.geom::geography,10000,false) AS nearby
		FROM zones z CROSS JOIN path p`, lineJSON(path), string(raw)).Scan(&checks).Error
	if err != nil {
		return false, err
	}
	var intersects bool
	for _, check := range checks {
		if check.Nearby || check.Intersects {
			relevant[check.ID] = true
		}
		intersects = intersects || check.Intersects
	}
	return intersects, nil
}

func checkedResult(tx *gorm.DB, line, check []point, req Request, zones []zone, relevant map[string]bool, status, label, detail string) (*model.FlightRoute, error) {
	coverage, err := queryCoverage(tx, lineJSON(check), req.Options)
	if err != nil {
		return nil, err
	}
	for _, item := range zones {
		if item.Unresolved {
			coverage.AltitudeCheck = "unresolved"
		}
	}
	var saved []model.KeepOutZone
	var detoured bool
	for _, item := range zones {
		if relevant[item.ID] {
			saved = append(saved, item.KeepOutZone)
			detoured = detoured || item.DirectBlocker
		}
	}
	if status == "draft" && (coverage.Status != "covered" || coverage.AltitudeCheck == "unresolved") {
		status, label = "draft_with_gaps", "Recreational draft · airspace checks incomplete."
		if coverage.Status == "unavailable" && !detoured && len(req.Avoid) == 0 {
			status, label = "preview", directLabel
		}
	}
	return routeResult(line, status, label, detail, &coverage, saved), nil
}

func altitudeBand(options model.RouteOptions) (float64, float64) {
	if options.AltitudeFt != nil {
		return *options.AltitudeFt, *options.AltitudeFt
	}
	if options.CeilingFt != nil {
		return 0, *options.CeilingFt
	}
	return 0, 400
}

func coverageFor(options model.RouteOptions, status string) model.AirspaceCoverage {
	altitudeCheck := "AGL"
	if status == "unchecked" || status == "unavailable" {
		altitudeCheck = "unchecked"
	}
	coverage := model.AirspaceCoverage{Status: status, AltitudeCheck: altitudeCheck,
		AltitudeFt: options.AltitudeFt, CeilingFt: options.CeilingFt,
		Unchecked: []string{"published restricted airspace", "temporary restrictions", "terrain", "weather"}}
	if coverage.AltitudeFt == nil && coverage.CeilingFt == nil && recreational(options.Profile) {
		ceiling := 400.0
		coverage.CeilingFt = &ceiling
	}
	return coverage
}

func (p Planner) Coverage(ctx context.Context, location model.Coordinates) (model.AirspaceCoverage, error) {
	options := model.RouteOptions{}
	coverage := coverageFor(options, "unavailable")
	var err error
	if p.DB != nil {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		raw, _ := json.Marshal(struct {
			Type        string `json:"type"`
			Coordinates point  `json:"coordinates"`
		}{"Point", point{location.Lng, location.Lat}})
		coverage, err = queryCoverage(p.DB.WithContext(ctx), string(raw), options)
	}
	coverage.AltitudeCheck = "unchecked"
	coverage.CeilingFt = nil
	return coverage, err
}

func queryCoverage(tx *gorm.DB, geometry string, options model.RouteOptions) (model.AirspaceCoverage, error) {
	var result struct {
		Covered  bool
		Stale    bool
		Datasets string
	}
	err := tx.Raw(`WITH path AS (SELECT ST_SetSRID(ST_GeomFromGeoJSON(?),4326) AS geom),
		matched AS (
			SELECT c.* FROM airspace_dataset_coverage c, path p
			WHERE c.deleted_at IS NULL AND ST_Intersects(c.geom,p.geom)
		), footprint AS (
			SELECT ST_Union(geom) FILTER (WHERE fresh_until >= now()) AS fresh,
				ST_Union(geom) AS all_coverage,
				COALESCE(json_agg(json_build_object('source',source,'country',country,'freshUntil',fresh_until,
				'boundaryAttribution',CASE WHEN country='NG' THEN 'geoBoundaries · GRID3 · CC BY 4.0' ELSE boundary_version END) ORDER BY source,country), '[]') AS datasets
			FROM matched
		)
		SELECT COALESCE(ST_Covers(f.fresh,p.geom),false) AS covered,
		COALESCE(ST_Covers(f.all_coverage,p.geom),false) AS stale, f.datasets
		FROM footprint f, path p`, geometry).Row().Scan(&result.Covered, &result.Stale, &result.Datasets)
	coverage := coverageFor(options, "unavailable")
	if err != nil {
		return coverage, err
	}
	if err := json.Unmarshal([]byte(result.Datasets), &coverage.Datasets); err != nil {
		return coverage, err
	}
	switch {
	case result.Covered:
		coverage.Status = "covered"
	case result.Stale:
		coverage.Status = "stale"
	case len(coverage.Datasets) > 0:
		coverage.Status = "partial"
	}
	return coverage, nil
}

func routeResult(line []point, status, label, detail string, coverage *model.AirspaceCoverage, zones []model.KeepOutZone) *model.FlightRoute {
	route := &model.FlightRoute{Status: status, Label: label, Detail: detail, Coverage: coverage, KeepOutZones: zones}
	if len(line) > 1 {
		route.Geometry = model.RouteLine{Type: "LineString", Coordinates: line}
		for i := 1; i < len(line); i++ {
			route.DistanceMeters += Haversine(line[i-1], line[i])
		}
	}
	return route
}

func lineJSON(path []point) string {
	if len(path) == 1 {
		value, _ := json.Marshal(map[string]any{"type": "Point", "coordinates": path[0]})
		return string(value)
	}
	value, _ := json.Marshal(model.RouteLine{Type: "LineString", Coordinates: path})
	return string(value)
}

func Haversine(a, b point) float64 {
	const radians = math.Pi / 180
	const earthRadius = 6371008.8
	lat, endLat := a[1]*radians, b[1]*radians
	dLat := math.Sin((endLat - lat) / 2)
	dLng := math.Sin((b[0] - a[0]) * radians / 2)
	h := dLat*dLat + math.Cos(lat)*math.Cos(endLat)*dLng*dLng
	return 2 * earthRadius * math.Asin(math.Sqrt(min(1, h)))
}
