package airspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	airportInventory           = "airport_inventory"
	publishedRestrictions      = "published_restrictions"
	nigeriaBoundaryAttribution = "geoBoundaries · GRID3 · CC BY 4.0"
	ukBoundaryAttribution      = "geoBoundaries · Eurostat · CC BY 4.0"
)

type datasetMetadata struct {
	Type, Publisher, Attribution, BoundaryAttribution string
	Effective                                         *time.Time
	Verified                                          bool
}

type manifestFile struct {
	Path, SHA256, Version string
	RetrievedAt           time.Time
}

type catalogManifest struct {
	DatasetID, Country, DatasetType, Publisher, Attribution, BoundaryAttribution string
	Data, Footprint                                                              manifestFile
	EffectiveAt                                                                  *time.Time
	FreshUntil                                                                   time.Time
	VerifiedRestrictionCoverage                                                  bool
}

type ManifestReport struct {
	DatasetID string
	ImportReport
}

type restrictionLimit struct {
	Feet      *float64
	Reference string
}

type restrictionFeature struct {
	Type, ID              string
	Geometry              json.RawMessage
	Properties            json.RawMessage
	name, kind, reference string
	floor                 float64
	ceiling               *float64
}

var catalogID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)

func ImportManifest(ctx context.Context, db *gorm.DB, path string, dryRun bool) (ManifestReport, error) {
	var manifest catalogManifest
	payload, err := os.ReadFile(path)
	if err != nil {
		return ManifestReport{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return ManifestReport{}, fmt.Errorf("decode manifest: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return ManifestReport{}, errors.New("manifest must contain one JSON document")
	}
	if err := manifest.validate(); err != nil {
		return ManifestReport{}, err
	}
	data, err := manifest.Data.read(filepath.Dir(path))
	if err != nil {
		return ManifestReport{}, fmt.Errorf("read dataset: %w", err)
	}
	boundary, err := manifest.Footprint.read(filepath.Dir(path))
	if err != nil {
		return ManifestReport{}, fmt.Errorf("read footprint: %w", err)
	}
	snapshot := Snapshot{
		Country: manifest.Country, CSV: data, Boundary: boundary,
		CSVVersion: manifest.Data.Version, BoundaryVersion: manifest.Footprint.Version,
		CSVRetrieved: manifest.Data.RetrievedAt, BoundaryRetrieved: manifest.Footprint.RetrievedAt,
		FreshFor: manifest.FreshUntil.Sub(manifest.Data.RetrievedAt), DryRun: dryRun,
	}
	metadata := datasetMetadata{Type: manifest.DatasetType, Publisher: manifest.Publisher,
		Attribution: manifest.Attribution, BoundaryAttribution: manifest.BoundaryAttribution,
		Effective: manifest.EffectiveAt, Verified: manifest.VerifiedRestrictionCoverage}
	var report ImportReport
	switch manifest.DatasetType {
	case airportInventory:
		report, err = importAirports(ctx, db, snapshot, metadata)
	case publishedRestrictions:
		report, err = importRestrictions(ctx, db, manifest.DatasetID, snapshot, manifest.FreshUntil, metadata)
	}
	return ManifestReport{DatasetID: manifest.DatasetID, ImportReport: report}, err
}

func (m catalogManifest) validate() error {
	if !validCatalogCountry(m.Country) || strings.TrimSpace(m.Publisher) == "" ||
		strings.TrimSpace(m.Attribution) == "" || strings.TrimSpace(m.BoundaryAttribution) == "" ||
		m.FreshUntil.IsZero() {
		return errors.New("manifest requires an ISO country, publisher, attributions and a freshness date")
	}
	switch m.DatasetType {
	case airportInventory:
		if m.DatasetID != airportSource || m.VerifiedRestrictionCoverage || !m.FreshUntil.After(m.Data.RetrievedAt) {
			return errors.New("airport inventory requires the OurAirports dataset ID and freshness after retrieval")
		}
	case publishedRestrictions:
		if !catalogID.MatchString(m.DatasetID) || m.EffectiveAt == nil || m.EffectiveAt.IsZero() ||
			!m.FreshUntil.After(*m.EffectiveAt) || m.EffectiveAt.After(time.Now()) {
			return errors.New("restrictions require a lowercase dataset ID and valid effective and freshness dates")
		}
	default:
		return fmt.Errorf("unsupported dataset type %q", m.DatasetType)
	}
	return nil
}

// Legacy zone sources are also used as identifiers in saved routes.
func zoneDisplaySource(source, attribution string) string {
	if catalogID.MatchString(source) {
		return attribution
	}
	return source
}

func validCatalogCountry(country string) bool {
	return len(country) == 2 && strings.Trim(country, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") == ""
}

func (f manifestFile) read(dir string) ([]byte, error) {
	if f.Path == "" || f.Version == "" || f.RetrievedAt.IsZero() {
		return nil, errors.New("path, version and retrieval timestamp are required")
	}
	path := f.Path
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(f.SHA256, checksum(raw)) {
		return nil, fmt.Errorf("%s SHA-256 mismatch", f.Path)
	}
	return raw, nil
}

func checksum(raw []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func importRestrictions(ctx context.Context, db *gorm.DB, source string, s Snapshot, freshUntil time.Time, metadata datasetMetadata) (ImportReport, error) {
	report := ImportReport{Country: s.Country, CSVSHA256: checksum(s.CSV), BoundarySHA256: checksum(s.Boundary),
		FreshUntil: freshUntil, DryRun: s.DryRun}
	features, err := parseRestrictions(s.CSV)
	if err != nil {
		return report, err
	}
	boundary, err := ParseArea(s.Boundary)
	if err != nil {
		return report, fmt.Errorf("invalid restriction footprint: %w", err)
	}
	if len(boundary) == 0 {
		return report, errors.New("restriction footprint must contain a polygon")
	}
	report.Records, report.Zones = len(features), len(features)
	return report, catalogTransaction(ctx, db, source, s.Country, s.DryRun, func(tx *gorm.DB) error {
		if err := saveCoverage(tx, source, s, report, boundary, metadata); err != nil {
			return err
		}
		if err := reconcileRestrictions(tx, source, s.Country, features); err != nil {
			return err
		}
		var overlaps bool
		if err := tx.Raw(`SELECT EXISTS (
			SELECT 1 FROM airspace_dataset_coverage c
			JOIN airspace_source_records r USING (source, country)
			JOIN airspace_keep_out_zones z ON z.source_record_id=r.id
			WHERE c.source=? AND c.country=? AND r.deleted_at IS NULL AND z.deleted_at IS NULL
			AND ST_Intersects(c.geom,z.geom))`, source, s.Country).Row().Scan(&overlaps); err != nil {
			return err
		}
		if !overlaps {
			return errors.New("footprint does not intersect any restriction in the snapshot")
		}
		return nil
	})
}

func parseRestrictions(raw []byte) ([]restrictionFeature, error) {
	var collection struct {
		Type     string
		CRS      json.RawMessage
		Features []restrictionFeature
	}
	if err := json.Unmarshal(raw, &collection); err != nil {
		return nil, err
	}
	if collection.Type != "FeatureCollection" || len(collection.Features) == 0 ||
		(len(collection.CRS) != 0 && string(collection.CRS) != "null") {
		return nil, errors.New("restrictions require a nonempty RFC 7946 FeatureCollection")
	}
	seen := make(map[string]bool, len(collection.Features))
	for i := range collection.Features {
		feature := &collection.Features[i]
		if feature.Type != "Feature" || strings.TrimSpace(feature.ID) == "" || seen[feature.ID] {
			return nil, fmt.Errorf("invalid or duplicate restriction feature ID %q", feature.ID)
		}
		seen[feature.ID] = true
		if err := feature.normalize(); err != nil {
			return nil, fmt.Errorf("restriction %q: %w", feature.ID, err)
		}
	}
	return collection.Features, nil
}

func (f *restrictionFeature) normalize() error {
	var shape struct{ Type string }
	if err := json.Unmarshal(f.Geometry, &shape); err != nil {
		return err
	}
	if shape.Type != "Polygon" && shape.Type != "MultiPolygon" {
		return errors.New("geometry must be a Polygon or MultiPolygon")
	}
	geometry, err := ParseArea(f.Geometry)
	if err != nil {
		return err
	}
	if len(geometry) == 0 {
		return errors.New("geometry is empty")
	}
	var props struct {
		Name, Kind        string
		Floor, Ceiling    restrictionLimit
		ActivationUnknown *bool
		Activation        json.RawMessage
	}
	if err := json.Unmarshal(f.Properties, &props); err != nil {
		return err
	}
	if strings.TrimSpace(props.Name) == "" || !slices.Contains([]string{"prohibited", "restricted", "danger"}, props.Kind) ||
		props.ActivationUnknown == nil || len(props.Activation) == 0 || bytes.Equal(props.Activation, []byte("null")) {
		return errors.New("name, restriction kind and activation conditions are required")
	}
	if !validRestrictionLimit(props.Floor, false) || !validRestrictionLimit(props.Ceiling, true) ||
		(props.Ceiling.Feet != nil && routeReference(props.Floor.Reference) == routeReference(props.Ceiling.Reference) &&
			*props.Ceiling.Feet < *props.Floor.Feet) {
		return errors.New("invalid altitude limits or references")
	}
	f.Geometry, f.name, f.kind = geometry, props.Name, props.Kind
	f.reference, f.floor, f.ceiling = routeReference(props.Floor.Reference), *props.Floor.Feet, props.Ceiling.Feet
	if props.Ceiling.Reference != "UNL" && routeReference(props.Ceiling.Reference) != f.reference {
		f.reference = "MIXED"
	}
	return nil
}

func validRestrictionLimit(limit restrictionLimit, upper bool) bool {
	if limit.Reference == "UNL" {
		return upper && limit.Feet == nil
	}
	if limit.Feet == nil {
		return false
	}
	switch limit.Reference {
	case "SFC":
		return *limit.Feet == 0
	case "AGL", "STD":
		return *limit.Feet >= 0
	case "MSL", "UNKNOWN":
		return true
	}
	return false
}

func routeReference(reference string) string {
	if reference == "SFC" {
		return "AGL"
	}
	return reference
}

type restrictionRow struct {
	ID, Name, Kind, Reference string
	Geometry, Properties      json.RawMessage
	Floor                     float64
	Ceiling                   *float64
}

func reconcileRestrictions(tx *gorm.DB, source, country string, features []restrictionFeature) error {
	ids := make([]string, 0, len(features))
	for batch := range slices.Chunk(features, 100) {
		rows := make([]restrictionRow, 0, len(batch))
		for _, feature := range batch {
			ids = append(ids, feature.ID)
			rows = append(rows, restrictionRow{ID: feature.ID, Name: feature.name, Kind: feature.kind,
				Reference: feature.reference, Geometry: feature.Geometry, Properties: feature.Properties,
				Floor: feature.floor, Ceiling: feature.ceiling})
		}
		if err := saveRestrictionBatch(tx, source, country, rows); err != nil {
			return err
		}
	}
	return retireMissingCatalogFeatures(tx, source, country, ids)
}

func saveRestrictionBatch(tx *gorm.DB, source, country string, rows []restrictionRow) error {
	payload, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	const published = `WITH published AS (
		SELECT "ID", "Name", "Kind", "Reference", "Properties", "Floor", "Ceiling",
			ST_SetSRID(ST_GeomFromGeoJSON("Geometry"),4326) AS geom
		FROM jsonb_to_recordset(?::jsonb) AS feature(
			"ID" text, "Name" text, "Kind" text, "Reference" text, "Geometry" jsonb,
			"Properties" jsonb, "Floor" float8, "Ceiling" float8)
	)`
	var invalid []string
	if err := tx.Raw(published+` SELECT "ID" FROM published WHERE NOT ST_IsValid(geom) OR ST_IsEmpty(geom)`,
		string(payload)).Scan(&invalid).Error; err != nil {
		return err
	}
	if len(invalid) != 0 {
		return fmt.Errorf("invalid restriction geometry for feature %q", invalid[0])
	}
	return tx.Exec(published+`, saved AS (
		INSERT INTO airspace_source_records (source, feature_id, country, name, kind, properties, geom)
		SELECT ?, "ID", ?, "Name", "Kind", "Properties", ST_PointOnSurface(geom) FROM published
		ON CONFLICT (source, country, feature_id) DO UPDATE SET name=excluded.name, kind=excluded.kind,
			properties=excluded.properties, geom=excluded.geom, deleted_at=NULL
		RETURNING id, feature_id
	)
	INSERT INTO airspace_keep_out_zones (source_record_id, vertical_reference, floor_ft, ceiling_ft, geom)
	SELECT saved.id, "Reference", "Floor", "Ceiling", geom FROM saved JOIN published ON saved.feature_id=published."ID"
	ON CONFLICT (source_record_id) DO UPDATE SET vertical_reference=excluded.vertical_reference,
		floor_ft=excluded.floor_ft, ceiling_ft=excluded.ceiling_ft, geom=excluded.geom, deleted_at=NULL`,
		string(payload), source, country).Error
}

func catalogTransaction(ctx context.Context, db *gorm.DB, source, country string, dryRun bool, apply func(*gorm.DB) error) error {
	rollback := errors.New("catalog dry-run rollback")
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?), hashtext(?))", source, country).Error; err != nil {
			return err
		}
		if err := apply(tx); err != nil {
			return err
		}
		if dryRun {
			return rollback
		}
		return nil
	})
	if errors.Is(err, rollback) {
		return nil
	}
	return err
}

func retireMissingCatalogFeatures(tx *gorm.DB, source, country string, ids []string) error {
	if ids == nil {
		ids = []string{}
	}
	active, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	return tx.Exec(`WITH retired AS (
		UPDATE airspace_source_records SET deleted_at=now()
		WHERE source=? AND country=? AND deleted_at IS NULL
			AND feature_id NOT IN (SELECT jsonb_array_elements_text(?::jsonb))
		RETURNING id
	)
	UPDATE airspace_keep_out_zones SET deleted_at=now()
	WHERE deleted_at IS NULL AND source_record_id IN (SELECT id FROM retired)`, source, country, string(active)).Error
}

func RetireManifestDataset(ctx context.Context, db *gorm.DB, source, country string, dryRun bool) error {
	if !validCatalogCountry(country) ||
		(!catalogID.MatchString(source) && !(source == airportSource && country != airportBufferCountry)) {
		return errors.New("retirement requires a manifest dataset ID and country")
	}
	return catalogTransaction(ctx, db, source, country, dryRun, func(tx *gorm.DB) error {
		result := tx.Exec(`UPDATE airspace_dataset_coverage SET deleted_at=now()
			WHERE source=? AND country=? AND deleted_at IS NULL AND dataset_type IN (?, ?)`,
			source, country, airportInventory, publishedRestrictions)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("active dataset not found")
		}
		return retireMissingCatalogFeatures(tx, source, country, nil)
	})
}
