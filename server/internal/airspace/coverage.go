package airspace

import (
	"cmp"
	"context"
	"errors"
	"math"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/gorm"
)

const publishedCoverageSource = "NATS ENR 5.1"

type pointCheck struct {
	model.PointCoverage
	datasets []model.CoverageDataset
	err      error
}

func (p Planner) Coverage(ctx context.Context, location model.Coordinates) (model.AirspaceCoverage, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	terrain := startPointCheck(ctx, terrainSourceName, func(ctx context.Context, check *pointCheck) {
		checkTerrainPoint(ctx, p.Terrain, location, check)
	})
	var transactionReads sync.Mutex
	catalog := func(datasetType string) func() pointCheck {
		return startPointCheck(ctx, "", func(ctx context.Context, check *pointCheck) {
			// A PostgreSQL transaction shares a single connection across both reads.
			if p.DB != nil {
				if _, inTransaction := p.DB.Statement.ConnPool.(gorm.TxCommitter); inTransaction {
					transactionReads.Lock()
					defer transactionReads.Unlock()
				}
			}
			p.checkCatalogPoint(ctx, datasetType, location, check)
		})
	}
	airports := catalog(airportInventory)
	published := catalog(publishedRestrictions)

	elevation, airport, zones := terrain(), airports(), published()
	coverage := summarizePointCoverage(elevation, airport, zones)
	return coverage, errors.Join(elevation.err, airport.err, zones.err)
}

func startPointCheck(ctx context.Context, source string, run func(context.Context, *pointCheck)) func() pointCheck {
	fallback := pointCheck{PointCoverage: model.PointCoverage{Status: "unavailable", Source: source}}
	done := make(chan pointCheck, 1)
	go func() {
		result := fallback
		run(ctx, &result)
		done <- result
	}()
	return func() pointCheck {
		select {
		case result := <-done:
			return result
		case <-ctx.Done():
			// A completed check can be ready when the deadline fires.
			select {
			case result := <-done:
				return result
			default:
				result := fallback
				result.err = ctx.Err()
				return result
			}
		}
	}
}

func checkTerrainPoint(ctx context.Context, dem TerrainSource, location model.Coordinates, check *pointCheck) {
	if dem == nil {
		return
	}
	if _, disabled := dem.(unavailableDEM); disabled {
		return
	}
	at := point{location.Lng, location.Lat}
	sample, err := dem.Extrema(ctx, at, at, 0)
	var timeout net.Error
	switch {
	case ctx.Err() != nil:
		check.err = ctx.Err()
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled),
		errors.As(err, &timeout) && timeout.Timeout():
		check.err = err
	case err != nil, math.IsNaN(sample.LowMeters), math.IsNaN(sample.HighMeters),
		math.IsInf(sample.LowMeters, 0), math.IsInf(sample.HighMeters, 0), sample.LowMeters > sample.HighMeters:
		check.Status = "coverage_gap"
	default:
		check.Status = "covered"
	}
}

func (p Planner) checkCatalogPoint(ctx context.Context, datasetType string, location model.Coordinates, check *pointCheck) {
	if p.DB == nil {
		return
	}
	var rows []struct {
		model.CoverageDataset
		Priority int
	}
	check.err = p.DB.WithContext(ctx).Raw(`SELECT `+coverageSource+` AS source, country, fresh_until,
		CASE WHEN fresh_until <= now() THEN 1
			WHEN dataset_type = ? AND NOT verified_restriction_coverage THEN 2 ELSE 3 END AS priority,
		`+coverageAttribution+` AS boundary_attribution
		FROM airspace_dataset_coverage
		WHERE deleted_at IS NULL AND dataset_type = ?
		AND ST_Covers(geom, ST_SetSRID(ST_MakePoint(?, ?), 4326))
		ORDER BY priority DESC, fresh_until, source, country`, publishedRestrictions, datasetType, location.Lng, location.Lat).Scan(&rows).Error
	if check.err != nil || len(rows) == 0 {
		return
	}
	best := rows[0]
	check.Status = [...]string{"unavailable", "stale", "partial", "covered"}[best.Priority]
	check.FreshUntil = &best.FreshUntil
	var sources []string
	for _, row := range rows {
		check.datasets = append(check.datasets, row.CoverageDataset)
		if row.Priority == best.Priority && !slices.Contains(sources, row.Source) {
			sources = append(sources, row.Source)
		}
	}
	check.Source = strings.Join(sources, " · ")
}

func summarizePointCoverage(terrain, airports, zones pointCheck) model.AirspaceCoverage {
	coverage := coverageFor(model.RouteOptions{}, "unavailable")
	coverage.CeilingFt = nil
	coverage.Terrain = &terrain.PointCoverage
	coverage.Airports = &airports.PointCoverage
	coverage.PublishedKeepOutZones = &zones.PointCoverage
	coverage.Datasets = append(zones.datasets, airports.datasets...)
	slices.SortFunc(coverage.Datasets, func(a, b model.CoverageDataset) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Country, b.Country))
	})
	switch {
	case airports.Status == "covered" || zones.Status == "covered":
		coverage.Status = "covered"
	case zones.Status == "partial":
		coverage.Status = "partial"
	case airports.Status == "stale" || zones.Status == "stale":
		coverage.Status = "stale"
	}
	coverage.Unchecked = slices.DeleteFunc(coverage.Unchecked, func(item string) bool {
		return (item == "terrain" && terrain.Status == "covered") ||
			(item == publishedAirspace && zones.Status == "covered")
	})
	coverage.Unchecked = append(coverage.Unchecked, "flight clearance")
	return coverage
}
