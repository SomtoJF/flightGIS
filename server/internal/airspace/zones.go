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

const coverageAttribution = `CASE
	WHEN source='OurAirports' AND country='NG' THEN 'geoBoundaries · GRID3 · CC BY 4.0'
	WHEN source='NATS AIS' AND country='GB' THEN 'geoBoundaries · Eurostat · CC BY 4.0'
	ELSE boundary_version
END`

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
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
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
	var where string
	var args []any
	switch {
	case area.WholeCatalog:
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

	var rows []struct{ ID, Name, Source, Geometry string }
	err := tx.Raw(`SELECT z.id_external AS id, r.name, r.source, ST_AsGeoJSON(z.geom, 15) AS geometry
		FROM airspace_keep_out_zones z JOIN airspace_source_records r ON r.id = z.source_record_id
		WHERE z.deleted_at IS NULL AND r.deleted_at IS NULL AND r.source <> ? AND `+where+`
		ORDER BY r.name, z.id`, append([]any{obstacleSource}, args...)...).Scan(&rows).Error
	if err != nil {
		return nil, "", nil, nil, err
	}
	zones := make(model.AirspaceZones, 0, len(rows))
	for _, row := range rows {
		zones = append(zones, model.AirspaceZone{
			ZoneSummary: model.ZoneSummary{ID: row.ID, Name: row.Name, Kind: "keep_out", Source: row.Source},
			Attribution: row.Source, Geometry: json.RawMessage(row.Geometry),
		})
	}
	if area.WholeCatalog {
		status, datasets, err := catalogCoverage(tx, area.Country)
		published := status == "covered" && len(datasets) == 1 && datasets[0].Source == ukSource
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

func catalogCoverage(tx *gorm.DB, country string) (string, []model.CoverageDataset, error) {
	var datasets []model.CoverageDataset
	if err := tx.Raw(`SELECT source, country, fresh_until,
		`+coverageAttribution+` AS boundary_attribution
		FROM airspace_dataset_coverage WHERE deleted_at IS NULL AND source <> ? AND (? = '' OR country = ?) ORDER BY source, country`, obstacleSource, country, country).Scan(&datasets).Error; err != nil {
		return "unavailable", nil, err
	}
	if len(datasets) == 0 {
		return "unavailable", nil, nil
	}
	if hasStaleZoneDataset(datasets) {
		return "stale", datasets, nil
	}
	return "covered", datasets, nil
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
