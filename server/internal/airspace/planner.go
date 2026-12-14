package airspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
	"github.com/somtoJF/flightGIS/internal/weather"
	"gorm.io/gorm"
)

const (
	directLabel          = "Direct preview · airspace and weather unchecked."
	unresolvedActivation = "activation of potentially applicable published restrictions"
)

type Planner struct {
	DB      *gorm.DB
	Weather weather.Provider
	Terrain TerrainSource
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
	AltitudeUnresolved   bool
	ActivationUnresolved bool
	parts                []boundedPolygon
	anchor               point
}

func (p Planner) Compute(ctx context.Context, request Request) (*model.FlightRoute, error) {
	if len(request.Points) < 2 {
		return nil, errors.New("a route requires at least two points")
	}
	_, ceiling := altitudeBand(request.Options)
	if !(ceiling >= 0 && ceiling <= 60_000) || (request.Options.AltitudeFt != nil && request.Options.CeilingFt != nil) {
		return nil, errors.New("provide either an altitude or ceiling between 0 and 60,000 ft AGL")
	}
	minimum := request.Options.TerrainClearanceFt()
	if !(minimum >= 0 && minimum <= 60_000) {
		return nil, errors.New("minimum terrain clearance must be between 0 and 60,000 ft")
	}
	if request.Options.AltitudeFt == nil && minimum > ceiling {
		return nil, errors.New("minimum terrain clearance cannot exceed the AGL ceiling")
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
		result := routeResult(direct, "preview", label, "", &coverage, nil)
		result.Obstacles = obstacleCoverageUnavailable()
		return result, nil
	}
	if p.DB == nil {
		result := unavailable(direct, request)
		if p.Terrain != nil && len(request.Avoid) == 0 {
			var err error
			result, err = p.planTerrain(ctx, nil, request, direct, nil)
			if err != nil {
				return nil, err
			}
		}
		if request.Options.WeatherAware {
			return p.applyWeather(ctx, request, result, nil, false)
		}
		return result, nil
	}

	airspaceBudget := 12 * time.Second
	if request.Options.AltitudeFt != nil && p.Terrain != nil {
		airspaceBudget = 30 * time.Second
	}
	airspaceCtx, cancel := context.WithTimeout(ctx, airspaceBudget)
	defer cancel()
	var result *model.FlightRoute
	var zones []zone
	err := p.DB.WithContext(airspaceCtx).Transaction(func(tx *gorm.DB) error {
		var err error
		zones, err = loadZones(tx, request)
		if err != nil {
			return err
		}
		if p.Terrain != nil {
			result, err = p.planTerrain(airspaceCtx, tx, request, direct, zones)
		} else {
			result, err = plan(tx, request, direct, zones)
		}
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
	result := routeResult(direct, "preview", directLabel, "", &coverage, nil)
	if len(request.Avoid) > 0 {
		result = routeResult(nil, "unavailable", "Draft unavailable · keep-out checks unavailable.", "", &coverage, nil)
	}
	result.Obstacles = obstacleCoverageUnavailable()
	return result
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

type storedRouteZone struct {
	ID, Name, Source, Attribution, Geometry string
	VerticalReference                       string
	FloorReference, CeilingReference        string
	LocalType                               string
	Floor                                   float64
	Lng, Lat                                float64
	Ceiling                                 *float64
	ActivationUnknown                       bool
}

func loadZones(tx *gorm.DB, request Request) ([]zone, error) {
	rows, err := queryRouteZones(tx, request)
	if err != nil {
		return nil, err
	}
	low, high := altitudeBand(request.Options)
	zones := make([]zone, 0, len(rows)+len(request.Avoid))
	for _, row := range rows {
		applies, altitudeUnresolved := routeZoneAltitude(row, low, high)
		if !applies {
			continue
		}
		item := zone{
			KeepOutZone: model.KeepOutZone{ID: row.ID, Name: row.Name, Source: zoneDisplaySource(row.Source, row.Attribution),
				Attribution: row.Attribution, Geometry: json.RawMessage(row.Geometry)},
			anchor:             point{row.Lng, row.Lat},
			AltitudeUnresolved: altitudeUnresolved, ActivationUnresolved: row.ActivationUnknown,
		}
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

func queryRouteZones(tx *gorm.DB, request Request) ([]storedRouteZone, error) {
	const effective = `CASE WHEN ? > 0 AND r.source=? THEN ST_Buffer(z.geom::geography, ? / cos(pi()/128), 'quad_segs=32')::geometry
		WHEN ? > 0 THEN ST_Buffer(z.geom::geography, ?)::geometry ELSE z.geom END`
	clearance := request.Options.ExtraClearanceMeters
	envelope := routeEnvelope(request.Points, searchMargin+clearance+10000)
	var rows []storedRouteZone
	// Keep zones from stale snapshots in the check and report freshness independently.
	err := tx.Raw(`SELECT z.id_external AS id, r.name, r.source, COALESCE(NULLIF(c.attribution,''),r.source) AS attribution,
		ST_AsGeoJSON(`+effective+`, 15) AS geometry, z.vertical_reference, ST_X(r.geom) AS lng, ST_Y(r.geom) AS lat,
		z.floor_ft AS floor, z.ceiling_ft AS ceiling,
		COALESCE(r.properties->>'floorReference', r.properties#>>'{floor,reference}', '') AS floor_reference,
		COALESCE(r.properties->>'ceilingReference', r.properties#>>'{ceiling,reference}', '') AS ceiling_reference,
		COALESCE(r.properties->>'localType', '') AS local_type,
		(r.properties @> '{"activationUnknown":true}'::jsonb) AS activation_unknown
		FROM airspace_keep_out_zones z JOIN airspace_source_records r ON r.id=z.source_record_id
		LEFT JOIN airspace_dataset_coverage c ON c.source=r.source AND c.country=r.country
		WHERE z.deleted_at IS NULL AND r.deleted_at IS NULL AND z.geom && ST_MakeEnvelope(?,?,?,?,4326)
		ORDER BY z.id`, clearance, obstacleSource, clearance, clearance, clearance, envelope.minX, envelope.minY, envelope.maxX, envelope.maxY).Scan(&rows).Error
	return rows, err
}

func routeZoneAltitude(row storedRouteZone, low, high float64) (applies, unresolved bool) {
	if row.Source == obstacleSource {
		return true, false
	}
	if row.Source != ukSource {
		if row.VerticalReference != "AGL" {
			return true, true
		}
		return row.Floor <= high && (row.Ceiling == nil || *row.Ceiling >= low), false
	}
	// For near-surface UK drafts, FL500 is far above even the highest terrain
	// plus the AGL ceiling and plausible pressure and temperature corrections.
	// Lower flight levels still need a local conversion.
	if row.FloorReference == "STD" && row.Floor >= 50_000 && high <= model.DefaultRouteCeilingFt {
		return false, false
	}
	floorKnown := row.FloorReference == "SFC" && row.Floor == 0
	ceilingKnown := row.CeilingReference == "SFC" && row.Ceiling != nil
	// The planner accepts AGL. MSL and flight levels need terrain or pressure
	// data before they can rule out a published volume.
	if ceilingKnown && *row.Ceiling < low {
		// UK aerodrome restrictions use height above the airfield.
		if row.LocalType == "FRZ" || row.LocalType == "RPZ" {
			return true, true
		}
		return false, false
	}
	return true, !floorKnown || !ceilingKnown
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
		ID           string          `json:"id"`
		Geometry     json.RawMessage `json:"geometry"`
		NearbyMeters int             `json:"nearbyMeters"`
	}
	geometries := make([]zoneGeometry, 0, len(zones))
	for _, item := range zones {
		distance := 10_000
		if item.Source == obstacleSource {
			distance = 500
		}
		for i := 1; i < len(path); i++ {
			if item.near(path[i-1], path[i], float64(distance)) {
				geometries = append(geometries, zoneGeometry{item.ID, item.Geometry, distance})
				break
			}
		}
	}
	if len(geometries) == 0 {
		return false, nil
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
		zones AS (SELECT zone->>'id' AS id, (zone->>'nearbyMeters')::integer AS nearby_meters,
		    ST_SetSRID(ST_GeomFromGeoJSON(zone->'geometry'),4326) AS geom
			FROM jsonb_array_elements(?::jsonb) AS zone)
		SELECT z.id, ST_Intersects(z.geom,p.geom) AS intersects,
		ST_DWithin(z.geom::geography,p.geom::geography,z.nearby_meters,false) AS nearby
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
	saved, detoured, unknownActivation := summarizeRouteZones(zones, relevant, &coverage)
	if status == "draft" && (coverage.Status != "covered" || coverage.AltitudeCheck == "unresolved" || unknownActivation) {
		status, label = "draft_with_gaps", "Recreational draft · airspace checks incomplete."
		if coverage.Status == "unavailable" && !detoured && len(req.Avoid) == 0 {
			status, label = "preview", directLabel
		}
	}
	if status == "draft" && slices.Contains(coverage.Unchecked, publishedAirspace) {
		label = "Recreational draft · airport and heliport buffers checked."
	}
	result := routeResult(line, status, label, detail, &coverage, saved)
	result.Obstacles, err = queryObstacleCoverage(tx, check)
	for _, item := range zones {
		if item.Source == obstacleSource && item.DirectBlocker && relevant[item.ID] {
			result.DetourReasons = append(result.DetourReasons, model.RouteDetourReason{
				Kind: "obstacle", Name: item.Name, Coordinates: item.anchor,
			})
		}
	}
	return result, err
}

func summarizeRouteZones(zones []zone, relevant map[string]bool, coverage *model.AirspaceCoverage) ([]model.KeepOutZone, bool, bool) {
	var saved []model.KeepOutZone
	var detoured, unknownActivation bool
	for _, item := range zones {
		if !relevant[item.ID] {
			continue
		}
		saved = append(saved, item.KeepOutZone)
		detoured = detoured || item.DirectBlocker
		unknownActivation = unknownActivation || item.ActivationUnresolved
		if item.AltitudeUnresolved {
			coverage.AltitudeCheck = "unresolved"
		}
	}
	if unknownActivation {
		coverage.Unchecked = append(coverage.Unchecked, unresolvedActivation)
	}
	return saved, detoured, unknownActivation
}

func altitudeBand(options model.RouteOptions) (float64, float64) {
	if options.AltitudeFt != nil {
		return *options.AltitudeFt, *options.AltitudeFt
	}
	if options.CeilingFt != nil {
		return 0, *options.CeilingFt
	}
	return 0, model.DefaultRouteCeilingFt
}

func coverageFor(options model.RouteOptions, status string) model.AirspaceCoverage {
	altitudeCheck := "AGL"
	if status == "unchecked" || status == "unavailable" {
		altitudeCheck = "unchecked"
	}
	coverage := model.AirspaceCoverage{Status: status, AltitudeCheck: altitudeCheck,
		AltitudeFt: options.AltitudeFt, CeilingFt: options.CeilingFt,
		Unchecked: []string{publishedAirspace, "temporary restrictions", "terrain", "weather"}}
	if coverage.AltitudeFt == nil && coverage.CeilingFt == nil && recreational(options.Profile) {
		ceiling := model.DefaultRouteCeilingFt
		coverage.CeilingFt = &ceiling
	}
	return coverage
}

func queryCoverage(tx *gorm.DB, geometry string, options model.RouteOptions) (model.AirspaceCoverage, error) {
	var result struct {
		Covered   bool
		Published bool
		Stale     bool
		Datasets  string
	}
	err := tx.Raw(`WITH path AS (SELECT ST_SetSRID(ST_GeomFromGeoJSON(?),4326) AS geom),
		matched AS (
			SELECT c.*, ST_Intersection(c.geom,p.geom) AS overlap FROM airspace_dataset_coverage c, path p
			WHERE c.deleted_at IS NULL AND c.dataset_type IN (?, ?) AND ST_Intersects(c.geom,p.geom)
		), footprint AS (
			SELECT ST_Union(overlap) FILTER (WHERE fresh_until > now() AND ((`+restrictionFootprint+`) OR (`+airportBufferFootprint+`))) AS fresh,
				ST_Union(overlap) FILTER (WHERE fresh_until > now() AND (`+restrictionFootprint+`)) AS published,
				ST_Union(overlap) FILTER (WHERE fresh_until <= now()) AS stale,
				COALESCE(json_agg(json_build_object('source',`+coverageSource+`,'country',country,'freshUntil',fresh_until,
				'boundaryAttribution',`+coverageAttribution+`) ORDER BY source,country), '[]') AS datasets
			FROM matched
		)
		SELECT COALESCE(ST_Covers(f.fresh,p.geom),false) AS covered,
		COALESCE(ST_Covers(f.stale,p.geom),false) AS stale, f.datasets,
		COALESCE(ST_Covers(f.published,p.geom),false) AS published
		FROM footprint f, path p`, geometry, airportInventory, publishedRestrictions).Row().Scan(&result.Covered, &result.Stale, &result.Datasets, &result.Published)
	coverage := coverageFor(options, "unavailable")
	if err != nil {
		return coverage, err
	}
	if err := json.Unmarshal([]byte(result.Datasets), &coverage.Datasets); err != nil {
		return coverage, err
	}
	if result.Published {
		coverage.Unchecked = slices.DeleteFunc(coverage.Unchecked, func(check string) bool { return check == publishedAirspace })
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
