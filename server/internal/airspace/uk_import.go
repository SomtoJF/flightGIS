package airspace

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	ukSource  = "NATS AIS"
	ukCountry = "GB"
)

type UKSnapshot struct {
	Archive, Boundary            []byte
	BoundaryVersion              string
	Effective, FreshUntil        time.Time
	Retrieved, BoundaryRetrieved time.Time
	DryRun                       bool
}

type UKImportReport struct {
	Records, Zones            int
	Kinds                     map[string]int
	ArchiveSHA256, AIXMSHA256 string
	BoundarySHA256            string
	Effective, FreshUntil     time.Time
	DryRun                    bool
}

type ukZoneProperties struct {
	Designator        string           `json:"designator"`
	LocalType         string           `json:"localType,omitempty"`
	FloorReference    string           `json:"floorReference"`
	CeilingReference  string           `json:"ceilingReference"`
	Floor             aixmMeasure      `json:"floor"`
	Ceiling           aixmMeasure      `json:"ceiling"`
	ActivationUnknown bool             `json:"activationUnknown"`
	Activations       []aixmActivation `json:"activations,omitempty"`
	Notes             []string         `json:"notes,omitempty"`
}

func ImportUK(ctx context.Context, db *gorm.DB, snapshot UKSnapshot) (UKImportReport, error) {
	report := UKImportReport{Effective: snapshot.Effective, FreshUntil: snapshot.FreshUntil,
		DryRun: snapshot.DryRun, Kinds: make(map[string]int)}
	if snapshot.Effective.IsZero() || !snapshot.FreshUntil.After(snapshot.Effective) ||
		snapshot.Retrieved.IsZero() || snapshot.BoundaryRetrieved.IsZero() || snapshot.BoundaryVersion == "" {
		return report, errors.New("UK snapshot needs release dates, retrieval dates, and a boundary version")
	}
	payload, err := readNATSArchive(snapshot.Archive, snapshot.Effective.Format("20060102"))
	if err != nil {
		return report, err
	}
	message, err := parseAIXM(payload, snapshot.Effective)
	if err != nil {
		return report, err
	}
	boundary, err := ParseArea(snapshot.Boundary)
	if err != nil {
		return report, fmt.Errorf("UK coverage: %w", err)
	}
	if len(boundary) == 0 {
		return report, errors.New("UK coverage requires an area")
	}

	report.Records = len(message.Zones)
	report.ArchiveSHA256 = fmt.Sprintf("%x", sha256.Sum256(snapshot.Archive))
	report.AIXMSHA256 = fmt.Sprintf("%x", sha256.Sum256(payload))
	report.BoundarySHA256 = fmt.Sprintf("%x", sha256.Sum256(snapshot.Boundary))
	dryRun := errors.New("UK import dry-run rollback")
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", ukSource).Error; err != nil {
			return err
		}
		if err := reconcileUKZones(tx, message, &report); err != nil {
			return err
		}
		if err := saveUKCoverage(tx, snapshot, report, boundary); err != nil {
			return err
		}
		if snapshot.DryRun {
			return dryRun
		}
		if snapshot.Effective.After(time.Now()) {
			return errors.New("cannot publish a UK snapshot before its effective date")
		}
		return nil
	})
	if errors.Is(err, dryRun) {
		err = nil
	}
	return report, err
}

func reconcileUKZones(tx *gorm.DB, message aixmMessage, report *UKImportReport) error {
	borders := make(map[string]aixmCurve, len(message.Borders))
	for _, border := range message.Borders {
		key := "urn:uuid:" + border.ID
		if border.ID == "" || len(borders[key].Segments.Items) != 0 || len(border.Curve.Segments.Items) == 0 {
			return fmt.Errorf("invalid or duplicate AIXM border %q", border.ID)
		}
		borders[key] = border.Curve
	}
	ids := make([]string, 0, len(message.Zones))
	for _, record := range message.Zones {
		kind, err := importUKZone(tx, record, borders)
		if err != nil {
			return fmt.Errorf("AIXM airspace %s: %w", record.ID, err)
		}
		ids = append(ids, record.ID)
		report.Kinds[kind]++
		report.Zones++
	}
	return retireMissingCatalogFeatures(tx, ukSource, ukCountry, ids)
}

func importUKZone(tx *gorm.DB, record aixmZone, borders map[string]aixmCurve) (string, error) {
	slice := record.Slices[0]
	if slice.Interpretation != "SNAPSHOT" || slice.Designator == "" || strings.TrimSpace(slice.Name) == "" ||
		(slice.Kind != "P" && slice.Kind != "R" && slice.Kind != "D") {
		return "", fmt.Errorf("invalid AIXM snapshot time slice %q", slice.Designator)
	}
	if len(slice.Components) != 1 || slice.Components[0].Operation != "BASE" || len(slice.Components[0].Volumes) != 1 {
		return "", fmt.Errorf("%s: expected one base airspace volume", slice.Designator)
	}
	volume := slice.Components[0].Volumes[0]
	floor, err := aixmAltitude(volume.Floor, volume.FloorRef)
	if err != nil {
		return "", err
	}
	ceiling, err := aixmAltitude(volume.Ceiling, volume.CeilingRef)
	if err != nil {
		return "", err
	}
	geometry, err := aixmGeometry(tx, volume.Surface, borders)
	if err != nil {
		return "", fmt.Errorf("%s: %w", slice.Designator, err)
	}
	properties, err := json.Marshal(ukZoneProperties{
		Designator: slice.Designator, LocalType: slice.LocalType, FloorReference: volume.FloorRef,
		CeilingReference: volume.CeilingRef, Floor: volume.Floor, Ceiling: volume.Ceiling,
		ActivationUnknown: aixmActivationUnresolved(slice), Activations: slice.Activations, Notes: slice.Notes,
	})
	if err != nil {
		return "", err
	}
	reference := volume.FloorRef
	if volume.FloorRef != volume.CeilingRef {
		reference = "mixed"
	}
	if err := saveUKZone(tx, record.ID, slice, geometry, properties, reference, floor, ceiling); err != nil {
		return "", fmt.Errorf("%s: %w", slice.Designator, err)
	}
	return slice.Kind, nil
}

func aixmAltitude(measure aixmMeasure, reference string) (float64, error) {
	value, err := strconv.ParseFloat(strings.TrimSpace(measure.Value), 64)
	if err != nil || !(value >= -2000 && value <= 100000) {
		return 0, fmt.Errorf("invalid AIXM altitude %q", measure.Value)
	}
	switch {
	case reference == "STD" && measure.Unit == "FL":
		return value * 100, nil
	case (reference == "SFC" || reference == "MSL") && measure.Unit == "FT":
		return value, nil
	default:
		return 0, fmt.Errorf("unsupported AIXM altitude reference %q with unit %q", reference, measure.Unit)
	}
}

func aixmActivationUnresolved(slice aixmZoneSlice) bool {
	if len(slice.Activations) == 0 {
		// Published aerodrome FRZ/RPZ apply continuously. Other entries may
		// describe conditional activation in AIP remarks or NOTAMs.
		return slice.LocalType != "FRZ" && slice.LocalType != "RPZ" && slice.Kind != "P"
	}
	for _, activation := range slice.Activations {
		if activation.Status != "ACTIVE" || len(activation.Schedules) != 0 || len(activation.Notes) != 0 {
			return true
		}
	}
	return false
}

func saveUKZone(tx *gorm.DB, id string, slice aixmZoneSlice, geometry, properties json.RawMessage,
	reference string, floor, ceiling float64,
) error {
	if err := validateCatalogGeometry(tx, geometry); err != nil {
		return fmt.Errorf("invalid AIXM polygon: %w", err)
	}
	return saveRestrictionZone(tx, ukSource, ukCountry, id, slice.Name, slice.Kind, properties, geometry, reference, floor, &ceiling)
}

func saveRestrictionZone(tx *gorm.DB, source, country, id, name, kind string, properties, geometry json.RawMessage, reference string, floor float64, ceiling *float64) error {
	return tx.Exec(`WITH published AS (SELECT ST_Multi(ST_GeomFromGeoJSON(?)) AS geom), source_row AS (
		INSERT INTO airspace_source_records (source, feature_id, country, name, kind, properties, geom)
		SELECT ?, ?, ?, ?, ?, ?::jsonb, ST_PointOnSurface(geom) FROM published
		ON CONFLICT (source, country, feature_id) DO UPDATE SET name=excluded.name, kind=excluded.kind,
			properties=excluded.properties, geom=excluded.geom, deleted_at=NULL
		RETURNING id
	)
	INSERT INTO airspace_keep_out_zones (source_record_id, vertical_reference, floor_ft, ceiling_ft, geom)
	SELECT id, ?, ?, ?, geom FROM source_row CROSS JOIN published
	ON CONFLICT (source_record_id) DO UPDATE SET vertical_reference=excluded.vertical_reference,
		floor_ft=excluded.floor_ft, ceiling_ft=excluded.ceiling_ft, geom=excluded.geom, deleted_at=NULL`,
		string(geometry), source, id, country, name, kind, string(properties), reference, floor, ceiling).Error
}

func saveUKCoverage(tx *gorm.DB, snapshot UKSnapshot, report UKImportReport, geometry json.RawMessage) error {
	// The shared catalog columns retain their original CSV names for compatibility.
	err := saveCoverage(tx, ukSource, Snapshot{
		Country: ukCountry, CSVVersion: "AIXM " + snapshot.Effective.Format(time.DateOnly),
		BoundaryVersion: snapshot.BoundaryVersion, CSVRetrieved: snapshot.Retrieved,
		BoundaryRetrieved: snapshot.BoundaryRetrieved,
	}, ImportReport{
		Records: report.Records, Zones: report.Zones, CSVSHA256: report.AIXMSHA256,
		BoundarySHA256: report.BoundarySHA256, FreshUntil: report.FreshUntil,
	}, geometry, datasetMetadata{Type: publishedRestrictions, Publisher: ukSource, Attribution: publishedCoverageSource,
		BoundaryAttribution: ukBoundaryAttribution, Effective: &snapshot.Effective, Verified: true})
	if err != nil {
		return err
	}
	var overlaps bool
	if err := tx.Raw(`SELECT EXISTS (
		SELECT 1 FROM airspace_dataset_coverage c
		JOIN airspace_source_records r ON r.source=c.source AND r.country=c.country
		WHERE c.source=? AND c.country=? AND c.deleted_at IS NULL AND r.deleted_at IS NULL
		AND ST_Covers(c.geom, r.geom)
	)`, ukSource, ukCountry).Row().Scan(&overlaps); err != nil {
		return err
	}
	if !overlaps {
		return errors.New("UK coverage does not contain any UK source records")
	}
	return nil
}
