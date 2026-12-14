package airspace

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	airportSource        = "OurAirports"
	airportBufferMeters  = 10000
	airportBufferCountry = "NG"
)

type Snapshot struct {
	Country                         string
	CSV, Boundary                   []byte
	CSVVersion, BoundaryVersion     string
	BoundaryAttribution             string
	CSVRetrieved, BoundaryRetrieved time.Time
	FreshFor                        time.Duration
	DryRun                          bool
}

type ImportReport struct {
	Country                           string
	Records, Heliports, Closed, Zones int
	CSVSHA256, BoundarySHA256         string
	FreshUntil                        time.Time
	DryRun                            bool
}

type airportRecord struct {
	FeatureID, Name, Kind string
	Lat, Lng              float64
	Properties            map[string]string
}

func Import(ctx context.Context, db *gorm.DB, snapshot Snapshot) (ImportReport, error) {
	snapshot.Country = strings.ToUpper(strings.TrimSpace(snapshot.Country))
	attribution := snapshot.BoundaryAttribution
	if attribution == "" && snapshot.Country == airportBufferCountry {
		attribution = nigeriaBoundaryAttribution
	}
	return importAirports(ctx, db, snapshot, datasetMetadata{
		Type: airportInventory, Publisher: airportSource, Attribution: airportSource, BoundaryAttribution: attribution,
	})
}

func importAirports(ctx context.Context, db *gorm.DB, snapshot Snapshot, metadata datasetMetadata) (ImportReport, error) {
	if !validCatalogCountry(snapshot.Country) ||
		snapshot.CSVVersion == "" || snapshot.BoundaryVersion == "" || snapshot.CSVRetrieved.IsZero() ||
		snapshot.BoundaryRetrieved.IsZero() || snapshot.FreshFor <= 0 {
		return ImportReport{}, errors.New("country, source versions, retrieval dates and positive freshness are required")
	}
	report := ImportReport{
		Country: snapshot.Country, DryRun: snapshot.DryRun,
		CSVSHA256:      checksum(snapshot.CSV),
		BoundarySHA256: checksum(snapshot.Boundary),
		FreshUntil:     snapshot.CSVRetrieved.Add(snapshot.FreshFor),
	}
	records, err := parseAirports(snapshot.CSV, &report)
	if err != nil {
		return report, err
	}
	geometry, err := ParseArea(snapshot.Boundary)
	if err != nil {
		return report, fmt.Errorf("coverage: %w", err)
	}
	if geometry == nil {
		return report, errors.New("coverage must contain a polygon")
	}

	err = catalogTransaction(ctx, db, airportSource, snapshot.Country, snapshot.DryRun, func(tx *gorm.DB) error {
		if err := saveCoverage(tx, airportSource, snapshot, report, geometry, metadata); err != nil {
			return err
		}
		return reconcileAirports(tx, snapshot.Country, records)
	})
	return report, err
}

func parseAirports(data []byte, report *ImportReport) ([]airportRecord, error) {
	reader := csv.NewReader(bytes.NewReader(data))
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("CSV header: %w", err)
	}
	columns := make(map[string]bool, len(header))
	for _, column := range header {
		if column == "" || columns[column] {
			return nil, errors.New("CSV column names must be distinct and nonempty")
		}
		columns[column] = true
	}
	for _, key := range []string{"id", "name", "type", "iso_country", "latitude_deg", "longitude_deg"} {
		if !columns[key] {
			return nil, fmt.Errorf("CSV missing %s column", key)
		}
	}
	var records []airportRecord
	seen := make(map[string]bool)
	for row := 2; ; row++ {
		fields, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("CSV row %d: %w", row, err)
		}
		props := make(map[string]string, len(header))
		for i, key := range header {
			props[key] = fields[i]
		}
		id, idErr := strconv.ParseUint(props["id"], 10, 64)
		lat, latErr := strconv.ParseFloat(props["latitude_deg"], 64)
		lng, lngErr := strconv.ParseFloat(props["longitude_deg"], 64)
		kind := props["type"]
		if idErr != nil || id == 0 || strconv.FormatUint(id, 10) != props["id"] || seen[props["id"]] ||
			latErr != nil || lngErr != nil || !(lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180) ||
			props["iso_country"] != report.Country || strings.TrimSpace(props["name"]) == "" || !validAirportKind(kind) {
			return nil, fmt.Errorf("CSV row %d: invalid or duplicate airport record", row)
		}
		seen[props["id"]] = true
		records = append(records, airportRecord{props["id"], props["name"], kind, lat, lng, props})
		report.Records++
		switch kind {
		case "heliport":
			report.Heliports++
		case "closed":
			report.Closed++
		}
	}
	if len(records) == 0 {
		return nil, errors.New("airport CSV is empty")
	}
	if report.Country == airportBufferCountry {
		report.Zones = report.Records - report.Closed
	}
	return records, nil
}

func validAirportKind(kind string) bool {
	switch kind {
	case "small_airport", "medium_airport", "large_airport", "heliport", "seaplane_base", "balloonport", "closed":
		return true
	}
	return false
}

func saveCoverage(tx *gorm.DB, source string, s Snapshot, r ImportReport, geometry json.RawMessage, metadata datasetMetadata) error {
	if err := validateCatalogGeometry(tx, geometry); err != nil {
		return fmt.Errorf("validate coverage: %w", err)
	}
	return tx.Exec(`INSERT INTO airspace_dataset_coverage
		(source, country, csv_sha256, csv_version, csv_retrieved_at, boundary_sha256, boundary_version,
		 boundary_retrieved_at, fresh_until, record_count, heliport_count, closed_count, zone_count, geom,
		 dataset_type, publisher, attribution, boundary_attribution, effective_at, verified_restriction_coverage)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ST_Multi(ST_SetSRID(ST_GeomFromGeoJSON(?),4326)), ?, ?, ?, ?, ?, ?)
		ON CONFLICT (source, country) DO UPDATE SET
		csv_sha256=excluded.csv_sha256, csv_version=excluded.csv_version, csv_retrieved_at=excluded.csv_retrieved_at,
		boundary_sha256=excluded.boundary_sha256, boundary_version=excluded.boundary_version,
		boundary_retrieved_at=excluded.boundary_retrieved_at, fresh_until=excluded.fresh_until,
		record_count=excluded.record_count, heliport_count=excluded.heliport_count, closed_count=excluded.closed_count,
		zone_count=excluded.zone_count, geom=excluded.geom, deleted_at=NULL, dataset_type=excluded.dataset_type,
		publisher=excluded.publisher, attribution=excluded.attribution, boundary_attribution=excluded.boundary_attribution,
		effective_at=excluded.effective_at, verified_restriction_coverage=excluded.verified_restriction_coverage`,
		source, s.Country, r.CSVSHA256, s.CSVVersion, s.CSVRetrieved, r.BoundarySHA256, s.BoundaryVersion,
		s.BoundaryRetrieved, r.FreshUntil, r.Records, r.Heliports, r.Closed, r.Zones, string(geometry),
		metadata.Type, metadata.Publisher, metadata.Attribution, metadata.BoundaryAttribution, metadata.Effective, metadata.Verified).Error
}

func validateCatalogGeometry(tx *gorm.DB, geometry json.RawMessage) error {
	var valid bool
	if err := tx.Raw(`SELECT ST_IsValid(g) AND NOT ST_IsEmpty(g)
		AND ST_CoveredBy(ST_Envelope(g), ST_MakeEnvelope(-180,-90,180,90,4326))
		FROM (SELECT ST_SetSRID(ST_GeomFromGeoJSON(?),4326) AS g) area`, string(geometry)).Row().Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return errors.New("geometry is not a valid WGS84 area")
	}
	return nil
}

func reconcileAirports(tx *gorm.DB, country string, records []airportRecord) error {
	payload, err := json.Marshal(records)
	if err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO airspace_source_records (source, feature_id, country, name, kind, properties, geom)
		SELECT ?, "FeatureID", ?, "Name", "Kind", "Properties", ST_SetSRID(ST_MakePoint("Lng","Lat"),4326)
		FROM jsonb_to_recordset(?::jsonb) AS airport(
			"FeatureID" text, "Name" text, "Kind" text, "Properties" jsonb, "Lng" float8, "Lat" float8)
		ON CONFLICT (source, country, feature_id) DO UPDATE SET name=excluded.name,
		kind=excluded.kind, properties=excluded.properties, geom=excluded.geom, deleted_at=NULL`,
		airportSource, country, string(payload)).Error; err != nil {
		return err
	}
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.FeatureID)
	}
	if err := retireMissingCatalogFeatures(tx, airportSource, country, ids); err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE airspace_keep_out_zones z SET deleted_at=now() FROM airspace_source_records r
		WHERE z.source_record_id=r.id AND r.source=? AND r.country=? AND z.deleted_at IS NULL
		AND (r.kind='closed' OR r.country<>?)`, airportSource, country, airportBufferCountry).Error; err != nil {
		return err
	}
	var matchesFootprint bool
	if err := tx.Raw(`SELECT EXISTS (
		SELECT 1 FROM airspace_source_records r JOIN airspace_dataset_coverage c
		ON r.source=c.source AND r.country=c.country
		WHERE r.source=? AND r.country=? AND r.deleted_at IS NULL AND ST_Covers(c.geom,r.geom)
	)`, airportSource, country).Row().Scan(&matchesFootprint); err != nil {
		return err
	}
	if !matchesFootprint {
		return errors.New("coverage does not contain any airport records for this country")
	}
	if country != airportBufferCountry {
		return nil
	}
	return tx.Exec(`INSERT INTO airspace_keep_out_zones (source_record_id, vertical_reference, floor_ft, geom)
		SELECT id, 'AGL', 0, ST_Multi(ST_Buffer(geom::geography, ?, 'quad_segs=32')::geometry)
		FROM airspace_source_records WHERE source=? AND country=? AND deleted_at IS NULL AND kind<>'closed'
		ON CONFLICT (source_record_id) DO UPDATE SET geom=excluded.geom, deleted_at=NULL`, airportBufferMeters, airportSource, country).Error
}
