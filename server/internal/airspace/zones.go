package airspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/gorm"
)

type ZoneArea struct {
	Boundary     json.RawMessage
	Center       model.Coordinates
	RadiusMeters float64
	WholeCatalog bool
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
		Unchecked: []string{"published restricted airspace", "temporary restrictions"},
	}
	if p.DB == nil {
		return nil, coverage, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var zones model.AirspaceZones
	err := p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		zones, coverage.Status, coverage.Datasets, err = queryZoneArea(tx, area)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		coverage.Status, coverage.Datasets = "unavailable", nil
		return nil, coverage, err
	}
	coverage.Stale = hasStaleZoneDataset(coverage.Datasets)
	return zones, coverage, nil
}

func queryZoneArea(tx *gorm.DB, area ZoneArea) (model.AirspaceZones, string, []model.CoverageDataset, error) {
	boundary := string(area.Boundary)
	var where string
	var args []any
	switch {
	case area.WholeCatalog:
		where = "TRUE"
	case area.RadiusMeters > 0:
		const center = "ST_SetSRID(ST_MakePoint(?,?),4326)::geography"
		args = []any{area.Center.Lng, area.Center.Lat, area.RadiusMeters}
		where = "ST_DWithin(z.geom::geography, " + center + ", ?)"
		if err := tx.Raw("SELECT ST_AsGeoJSON(ST_Buffer("+center+", ?)::geometry,15)", args...).Row().Scan(&boundary); err != nil {
			return nil, "", nil, err
		}
	default:
		where = "ST_Intersects(z.geom, ST_SetSRID(ST_GeomFromGeoJSON(?),4326))"
		args = []any{boundary}
	}

	var rows []struct{ ID, Name, Source, Geometry string }
	err := tx.Raw(`SELECT z.id_external AS id, r.name, r.source, ST_AsGeoJSON(z.geom, 15) AS geometry
		FROM airspace_keep_out_zones z JOIN airspace_source_records r ON r.id = z.source_record_id
		WHERE z.deleted_at IS NULL AND r.deleted_at IS NULL AND `+where+`
		ORDER BY r.name, z.id`, args...).Scan(&rows).Error
	if err != nil {
		return nil, "", nil, err
	}
	zones := make(model.AirspaceZones, 0, len(rows))
	for _, row := range rows {
		zones = append(zones, model.AirspaceZone{
			ZoneSummary: model.ZoneSummary{ID: row.ID, Name: row.Name, Kind: "keep_out", Source: row.Source},
			Attribution: row.Source, Geometry: json.RawMessage(row.Geometry),
		})
	}
	if area.WholeCatalog {
		status, datasets, err := catalogCoverage(tx)
		return zones, status, datasets, err
	}
	coverage, err := queryCoverage(tx, boundary, model.RouteOptions{})
	return zones, coverage.Status, coverage.Datasets, err
}

func catalogCoverage(tx *gorm.DB) (string, []model.CoverageDataset, error) {
	var datasets []model.CoverageDataset
	if err := tx.Raw(`SELECT source, country, fresh_until,
		CASE WHEN country='NG' THEN 'geoBoundaries · GRID3 · CC BY 4.0' ELSE boundary_version END AS boundary_attribution
		FROM airspace_dataset_coverage WHERE deleted_at IS NULL ORDER BY source, country`).Scan(&datasets).Error; err != nil {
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
		if dataset.FreshUntil.Before(now) {
			return true
		}
	}
	return false
}
