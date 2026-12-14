package airspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/gorm"
)

const publishedAirspace = "published restricted airspace"

const coverageAttribution = `COALESCE(NULLIF(boundary_attribution,''),boundary_version)`
const coverageSource = `COALESCE(NULLIF(attribution,''),source)`
const restrictionFootprint = `dataset_type = 'published_restrictions' AND verified_restriction_coverage`
const airportBufferFootprint = `dataset_type = 'airport_inventory' AND country = 'NG' AND zone_count > 0`

type ZoneArea struct {
	Boundary     json.RawMessage
	Center       model.Coordinates
	RadiusMeters float64
	WholeCatalog bool
	Country      string
}

type ZoneCoverage struct {
	Status    string                  `json:"status"`
	Stale     bool                    `json:"stale"`
	Datasets  []model.CoverageDataset `json:"datasets,omitempty"`
	Unchecked []string                `json:"unchecked"`
}

func (p Planner) Zones(ctx context.Context, area ZoneArea) (model.AirspaceZones, ZoneCoverage, error) {
	coverage := ZoneCoverage{
		Status:    "unavailable",
		Unchecked: zoneUnchecked(false),
	}
	if p.DB == nil {
		return nil, coverage, nil
	}
	budget := 5 * time.Second
	if area.WholeCatalog {
		budget = 12 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	var zones model.AirspaceZones
	err := p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		zones, coverage.Status, coverage.Datasets, coverage.Unchecked, err = queryZoneArea(tx, area)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		coverage.Status, coverage.Datasets = "unavailable", nil
		coverage.Unchecked = zoneUnchecked(false)
		return nil, coverage, err
	}
	coverage.Stale = hasStaleZoneDataset(coverage.Datasets)
	return zones, coverage, nil
}

func queryZoneArea(tx *gorm.DB, area ZoneArea) (model.AirspaceZones, string, []model.CoverageDataset, []string, error) {
	boundary := string(area.Boundary)
	geometry := "ST_AsGeoJSON(z.geom, 15)"
	var where string
	var args []any
	switch {
	case area.WholeCatalog:
		// Countrywide overlays need less detail than route checks or local maps.
		geometry = "ST_AsGeoJSON(z.overview_geom, 8)"
		where = "(? = '' OR r.country = ?)"
		args = []any{area.Country, area.Country}
	case area.RadiusMeters > 0:
		const center = "ST_SetSRID(ST_MakePoint(?,?),4326)::geography"
		args = []any{area.Center.Lng, area.Center.Lat, area.RadiusMeters}
		where = "ST_DWithin(z.geom::geography, " + center + ", ?)"
		if err := tx.Raw("SELECT ST_AsGeoJSON(ST_Buffer("+center+", ?)::geometry,15)", args...).Row().Scan(&boundary); err != nil {
			return nil, "", nil, nil, err
		}
	default:
		where = "ST_Intersects(z.geom, ST_SetSRID(ST_GeomFromGeoJSON(?),4326))"
		args = []any{boundary}
	}

	var rows []struct{ ID, Name, Source, Attribution, Geometry string }
	err := tx.Raw(`SELECT z.id_external AS id, r.name, r.source, COALESCE(NULLIF(c.attribution,''),r.source) AS attribution, `+geometry+` AS geometry
		FROM airspace_keep_out_zones z JOIN airspace_source_records r ON r.id = z.source_record_id
		LEFT JOIN airspace_dataset_coverage c ON c.source=r.source AND c.country=r.country
		WHERE z.deleted_at IS NULL AND r.deleted_at IS NULL AND r.source <> ? AND `+where+`
		ORDER BY r.name, z.id`, append([]any{obstacleSource}, args...)...).Scan(&rows).Error
	if err != nil {
		return nil, "", nil, nil, err
	}
	zones := make(model.AirspaceZones, 0, len(rows))
	for _, row := range rows {
		zones = append(zones, model.AirspaceZone{
			ZoneSummary: model.ZoneSummary{ID: row.ID, Name: row.Name, Kind: "keep_out", Source: zoneDisplaySource(row.Source, row.Attribution)},
			Attribution: row.Attribution, Geometry: json.RawMessage(row.Geometry),
		})
	}
	if area.WholeCatalog {
		status, datasets, published, err := catalogCoverage(tx, area.Country)
		return zones, status, datasets, zoneUnchecked(published), err
	}
	coverage, err := queryCoverage(tx, boundary, model.RouteOptions{})
	return zones, coverage.Status, coverage.Datasets, zoneUnchecked(!slices.Contains(coverage.Unchecked, publishedAirspace)), err
}

func zoneUnchecked(published bool) []string {
	if published {
		return []string{"temporary restrictions"}
	}
	return []string{publishedAirspace, "temporary restrictions"}
}

func catalogCoverage(tx *gorm.DB, country string) (string, []model.CoverageDataset, bool, error) {
	var rows []struct {
		model.CoverageDataset
		Fresh, Verified, AirportBuffers bool
	}
	if err := tx.Raw(`WITH matched AS (
		SELECT * FROM airspace_dataset_coverage WHERE deleted_at IS NULL AND dataset_type IN (?, ?)
			AND (? = '' OR country = ?)
	), verified_footprint AS (
		SELECT country, ST_Union(geom) AS geom, bool_or(source = ?) AS legacy_uk
		FROM matched WHERE fresh_until > now() AND (`+restrictionFootprint+`) GROUP BY country
	), verified_country AS (
		SELECT v.country FROM verified_footprint v WHERE v.legacy_uk OR EXISTS (
			SELECT 1 FROM matched a WHERE a.country = v.country AND a.dataset_type = ?
				AND ST_Covers(v.geom, a.geom)
		)
	)
	SELECT `+coverageSource+` AS source, country, fresh_until, fresh_until > now() AS fresh,
		`+coverageAttribution+` AS boundary_attribution, v.country IS NOT NULL AS verified,
		(`+airportBufferFootprint+`) AS airport_buffers
	FROM matched m LEFT JOIN verified_country v USING (country) ORDER BY source, country`,
		airportInventory, publishedRestrictions, country, country, ukSource, airportInventory).Scan(&rows).Error; err != nil {
		return "unavailable", nil, false, err
	}
	if len(rows) == 0 {
		return "unavailable", nil, false, nil
	}
	datasets := make([]model.CoverageDataset, 0, len(rows))
	countries, verified, checked := make(map[string]bool), make(map[string]bool), make(map[string]bool)
	var fresh bool
	for _, row := range rows {
		datasets = append(datasets, row.CoverageDataset)
		countries[row.Country] = true
		fresh = fresh || row.Fresh
		if row.Fresh && (row.Verified || row.AirportBuffers) {
			checked[row.Country] = true
		}
		if row.Fresh && row.Verified {
			verified[row.Country] = true
		}
	}
	switch {
	case len(checked) == len(countries):
		return "covered", datasets, len(verified) == len(countries), nil
	case fresh:
		return "partial", datasets, false, nil
	default:
		return "stale", datasets, false, nil
	}
}

func hasStaleZoneDataset(datasets []model.CoverageDataset) bool {
	now := time.Now()
	for _, dataset := range datasets {
		if !dataset.FreshUntil.After(now) {
			return true
		}
	}
	return false
}
