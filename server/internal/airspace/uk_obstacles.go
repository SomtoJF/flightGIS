package airspace

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/gorm"
)

const obstacleSource = "NATS AIS · ENR 5.4 Area 1"
const obstacleReleasePrefix = "AIXM "

type obstacleMessage struct {
	XMLName    xml.Name             `xml:"http://www.aixm.aero/schema/5.1/message AIXMBasicMessage"`
	Structures []publishedStructure `xml:"hasMember>VerticalStructure"`
	Areas      []struct {
		Kind    string `xml:"timeSlice>ObstacleAreaTimeSlice>type"`
		Members []struct {
			Ref string `xml:"http://www.w3.org/1999/xlink href,attr"`
		} `xml:"timeSlice>ObstacleAreaTimeSlice>obstacle"`
	} `xml:"hasMember>ObstacleArea"`
}

type publishedStructure struct {
	ID     string `xml:"identifier"`
	Slices []struct {
		Name           string `xml:"name"`
		Kind           string `xml:"type"`
		Interpretation string `xml:"interpretation"`
		Parts          []struct {
			Points []struct {
				Position aixmPosition `xml:"pos"`
				CRS      string       `xml:"srsName,attr"`
				Accuracy aixmMeasure  `xml:"horizontalAccuracy"`
			} `xml:"horizontalProjection_location>ElevatedPoint"`
			Surfaces []struct {
				aixmSurface
				Accuracy aixmMeasure `xml:"horizontalAccuracy"`
			} `xml:"horizontalProjection_surface>ElevatedSurface"`
			Curves []struct {
				aixmCurve
				Accuracy aixmMeasure `xml:"horizontalAccuracy"`
			} `xml:"horizontalProjection_linear>ElevatedCurve"`
		} `xml:"part>VerticalStructurePart"`
	} `xml:"timeSlice>VerticalStructureTimeSlice"`
}

type obstacleFootprint struct {
	Geometry     json.RawMessage `json:"geometry"`
	BufferMeters float64         `json:"bufferMeters"`
}

type obstacleRecord struct {
	ID    string              `json:"id"`
	Name  string              `json:"name"`
	Kind  string              `json:"kind"`
	Parts []obstacleFootprint `json:"parts"`
}

func ImportUKObstacles(ctx context.Context, db *gorm.DB, snapshot UKSnapshot) (UKImportReport, error) {
	report := UKImportReport{Effective: snapshot.Effective, FreshUntil: snapshot.FreshUntil, DryRun: snapshot.DryRun}
	if snapshot.Effective.IsZero() || !snapshot.FreshUntil.After(snapshot.Effective) ||
		snapshot.Retrieved.IsZero() || snapshot.BoundaryRetrieved.IsZero() || snapshot.BoundaryVersion == "" {
		return report, errors.New("obstacle snapshot requires release dates, retrieval dates, and a coverage version")
	}
	if !snapshot.DryRun && snapshot.Effective.After(time.Now()) {
		return report, errors.New("cannot publish a future obstacle snapshot")
	}
	payload, err := readNATSProduct(snapshot.Archive, "EG_OBS_DS_AREA1_FULL_"+snapshot.Effective.Format("20060102"))
	if err != nil {
		return report, err
	}
	message, err := parseObstacleMessage(payload)
	if err != nil {
		return report, err
	}
	boundary, err := ParseArea(snapshot.Boundary)
	if err != nil || len(boundary) == 0 {
		return report, fmt.Errorf("obstacle catalog requires WGS84 Area 1 coverage (got %d bytes): %v", len(boundary), err)
	}
	report.Records, report.Zones = len(message.Structures), len(message.Structures)
	report.ArchiveSHA256 = fmt.Sprintf("%x", sha256.Sum256(snapshot.Archive))
	report.AIXMSHA256 = fmt.Sprintf("%x", sha256.Sum256(payload))
	report.BoundarySHA256 = fmt.Sprintf("%x", sha256.Sum256(snapshot.Boundary))

	dryRun := errors.New("obstacle import dry-run rollback")
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", obstacleSource).Error; err != nil {
			return err
		}
		release := obstacleReleasePrefix + snapshot.Effective.Format(time.DateOnly)
		var newer bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM airspace_dataset_coverage
			WHERE source=? AND country=? AND deleted_at IS NULL AND csv_version > ?)`,
			obstacleSource, ukCountry, release).Scan(&newer).Error; err != nil {
			return err
		}
		if newer {
			return errors.New("a newer Area 1 obstacle snapshot is already active")
		}
		if err := reconcileObstacles(tx, message, snapshot.Effective); err != nil {
			return err
		}
		if err := saveCoverage(tx, obstacleSource, Snapshot{Country: ukCountry, CSVVersion: release,
			BoundaryVersion: snapshot.BoundaryVersion, CSVRetrieved: snapshot.Retrieved, BoundaryRetrieved: snapshot.BoundaryRetrieved},
			ImportReport{Records: report.Records, Zones: report.Zones, CSVSHA256: report.AIXMSHA256,
				BoundarySHA256: report.BoundarySHA256, FreshUntil: report.FreshUntil}, boundary,
			datasetMetadata{Type: "obstacles", Publisher: ukSource, Attribution: obstacleSource,
				BoundaryAttribution: ukBoundaryAttribution, Effective: &snapshot.Effective}); err != nil {
			return err
		}
		var overlaps bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM airspace_dataset_coverage c JOIN airspace_source_records r
			ON r.source=c.source AND r.country=c.country WHERE c.source=? AND c.country=?
			AND c.deleted_at IS NULL AND r.deleted_at IS NULL AND ST_Covers(c.geom,r.geom))`,
			obstacleSource, ukCountry).Scan(&overlaps).Error; err != nil {
			return err
		}
		if !overlaps {
			return errors.New("Area 1 coverage does not contain any published obstacle")
		}
		if snapshot.DryRun {
			return dryRun
		}
		return nil
	})
	if errors.Is(err, dryRun) {
		err = nil
	}
	return report, err
}

func parseObstacleMessage(payload []byte) (obstacleMessage, error) {
	var message obstacleMessage
	if err := xml.Unmarshal(payload, &message); err != nil {
		return message, err
	}
	if len(message.Areas) != 1 || message.Areas[0].Kind != "AREA1" || len(message.Structures) == 0 {
		return message, errors.New("snapshot does not contain an Area 1 obstacle catalog")
	}
	members := make(map[uuid.UUID]bool, len(message.Structures))
	for _, member := range message.Areas[0].Members {
		id, err := uuid.Parse(strings.TrimPrefix(member.Ref, "#urn:uuid:"))
		if err != nil || id == uuid.Nil || members[id] {
			return message, fmt.Errorf("invalid or duplicate Area 1 member %q", member.Ref)
		}
		members[id] = true
	}
	for _, structure := range message.Structures {
		id, err := uuid.Parse(structure.ID)
		if err != nil || !members[id] {
			return message, fmt.Errorf("invalid, duplicate or unlisted obstacle %q", structure.ID)
		}
		delete(members, id)
	}
	if len(members) > 0 {
		return message, errors.New("snapshot is missing referenced Area 1 obstacles")
	}
	return message, nil
}

func obstacleBuffer(accuracy aixmMeasure) (float64, error) {
	margin := 50.0
	if strings.TrimSpace(accuracy.Value) != "" {
		value, err := strconv.ParseFloat(strings.TrimSpace(accuracy.Value), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return 0, fmt.Errorf("invalid horizontal accuracy %q", accuracy.Value)
		}
		switch accuracy.Unit {
		case "FT":
			value *= 0.3048
		case "M":
		default:
			return 0, fmt.Errorf("unsupported horizontal accuracy unit %q", accuracy.Unit)
		}
		margin = max(margin, value)
	}
	// Circumscribe the nominal buffer despite polygon chord approximation.
	return margin / math.Cos(math.Pi/128), nil
}

func obstacleGeometry(tx *gorm.DB, structure publishedStructure) (obstacleRecord, error) {
	if len(structure.Slices) != 1 {
		return obstacleRecord{}, errors.New("expected one obstacle time slice")
	}
	slice := structure.Slices[0]
	if (slice.Interpretation != "BASELINE" && slice.Interpretation != "SNAPSHOT") || strings.TrimSpace(slice.Kind) == "" {
		return obstacleRecord{}, errors.New("invalid obstacle time slice")
	}
	id, err := uuid.Parse(structure.ID)
	if err != nil {
		return obstacleRecord{}, err
	}
	name := strings.TrimSpace(slice.Name)
	if name == "" {
		name = id.String()
	}
	kind := strings.ToLower(strings.ReplaceAll(slice.Kind, "_", " "))
	record := obstacleRecord{ID: id.String(), Name: "Published " + kind + " · " + name, Kind: kind}
	for _, part := range slice.Parts {
		if len(part.Points)+len(part.Surfaces)+len(part.Curves) != 1 {
			return record, errors.New("expected one published geometry per obstacle part")
		}
		for _, item := range part.Points {
			if item.Position.CRS == "" {
				item.Position.CRS = item.CRS
			}
			p, err := parseAIXMPosition(item.Position)
			if err != nil {
				return record, err
			}
			raw, err := json.Marshal(map[string]any{"type": "Point", "coordinates": p})
			if err != nil {
				return record, err
			}
			if err := record.addFootprint(raw, item.Accuracy); err != nil {
				return record, err
			}
		}
		for _, item := range part.Surfaces {
			raw, err := aixmGeometry(tx, item.aixmSurface, nil)
			if err != nil {
				return record, err
			}
			if err := record.addFootprint(raw, item.Accuracy); err != nil {
				return record, err
			}
		}
		for _, item := range part.Curves {
			if item.CRS != "" && item.CRS != epsg4326 {
				return record, errors.New("invalid EPSG:4326 obstacle curve")
			}
			var points []point
			for _, segment := range item.Segments.Items {
				part, err := aixmSegmentPoints(tx, segment)
				if err != nil {
					return record, err
				}
				if len(points) > 0 && points[len(points)-1] != part[0] {
					return record, errors.New("disconnected obstacle curve segments")
				}
				for _, p := range part {
					points = appendDistinctVertex(points, p)
				}
			}
			if len(points) < 2 {
				return record, errors.New("obstacle curve has fewer than two vertices")
			}
			raw, err := encodeLine(points)
			if err != nil {
				return record, err
			}
			if err := record.addFootprint(json.RawMessage(raw), item.Accuracy); err != nil {
				return record, err
			}
		}
	}
	if len(record.Parts) == 0 {
		return record, errors.New("missing obstacle footprint")
	}
	return record, nil
}

func (r *obstacleRecord) addFootprint(raw json.RawMessage, accuracy aixmMeasure) error {
	buffer, err := obstacleBuffer(accuracy)
	if err != nil {
		return err
	}
	r.Parts = append(r.Parts, obstacleFootprint{raw, buffer})
	return nil
}

func reconcileObstacles(tx *gorm.DB, message obstacleMessage, effective time.Time) error {
	const batchSize = 500
	ids := make([]string, 0, len(message.Structures))
	for start := 0; start < len(message.Structures); start += batchSize {
		var records []obstacleRecord
		for _, structure := range message.Structures[start:min(start+batchSize, len(message.Structures))] {
			record, err := obstacleGeometry(tx, structure)
			if err != nil {
				return fmt.Errorf("obstacle %s: %w", structure.ID, err)
			}
			records = append(records, record)
			ids = append(ids, record.ID)
		}
		if err := saveObstacleBatch(tx, records, effective); err != nil {
			return err
		}
	}
	return tx.Exec(`WITH retired AS (
		UPDATE airspace_source_records SET deleted_at=now()
		WHERE source=? AND country=? AND deleted_at IS NULL AND feature_id NOT IN ?
		RETURNING id
	) UPDATE airspace_keep_out_zones SET deleted_at=now()
	WHERE deleted_at IS NULL AND source_record_id IN (SELECT id FROM retired)`, obstacleSource, ukCountry, ids).Error
}

func saveObstacleBatch(tx *gorm.DB, records []obstacleRecord, effective time.Time) error {
	raw, err := json.Marshal(records)
	if err != nil {
		return err
	}
	result := tx.Exec(`WITH parts AS (
		SELECT r.id, r.name, r.kind, ST_GeomFromGeoJSON(part->'geometry') AS footprint,
		       (part->>'bufferMeters')::float8 AS buffer
		FROM jsonb_to_recordset(?::jsonb) AS r(id text, name text, kind text, parts jsonb)
		CROSS JOIN LATERAL jsonb_array_elements(r.parts) AS part
	), published AS (
		SELECT id, name, kind, ST_PointOnSurface(ST_Collect(footprint)) AS location,
		       ST_Multi(ST_Union(ST_Buffer(footprint::geography, buffer, 'quad_segs=32')::geometry)) AS geom
		FROM parts GROUP BY id, name, kind HAVING bool_and(ST_IsValid(footprint) AND NOT ST_IsEmpty(footprint))
	), source_rows AS (
		INSERT INTO airspace_source_records (source, feature_id, country, name, kind, properties, geom)
		SELECT ?, id, ?, name, kind, jsonb_build_object('effective', ?::text), location FROM published
		ON CONFLICT (source, country, feature_id) DO UPDATE SET name=excluded.name, kind=excluded.kind,
			properties=excluded.properties, geom=excluded.geom, deleted_at=NULL
		RETURNING id, feature_id
	)
	INSERT INTO airspace_keep_out_zones (source_record_id, vertical_reference, floor_ft, geom)
	SELECT r.id, 'AGL', 0, p.geom FROM source_rows r JOIN published p ON p.id=r.feature_id
	WHERE ST_IsValid(p.geom) AND NOT ST_IsEmpty(p.geom)
	ON CONFLICT (source_record_id) DO UPDATE SET geom=excluded.geom, deleted_at=NULL`,
		string(raw), obstacleSource, ukCountry, effective.Format(time.DateOnly))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != int64(len(records)) {
		return errors.New("invalid obstacle footprint or buffer")
	}
	return nil
}

func obstacleCoverageUnavailable() *model.ObstacleCoverage {
	return &model.ObstacleCoverage{Status: "unavailable", Source: obstacleSource, MinimumHeightMeters: 100}
}

func queryObstacleCoverage(tx *gorm.DB, path []point) (*model.ObstacleCoverage, error) {
	coverage := obstacleCoverageUnavailable()
	var row struct {
		CoversRoute bool
		Effective   string
		FreshUntil  time.Time
		Fresh       bool
	}
	result := tx.Raw(`WITH path AS (SELECT ST_GeomFromGeoJSON(?) AS geom)
		SELECT ST_Covers(c.geom,path.geom) AS covers_route, c.csv_version AS effective,
		    c.fresh_until, c.fresh_until > now() AS fresh
		FROM airspace_dataset_coverage c CROSS JOIN path
		WHERE c.source=? AND c.country=? AND c.deleted_at IS NULL AND ST_Intersects(c.geom,path.geom)`,
		lineJSON(path), obstacleSource, ukCountry).Scan(&row)
	if result.Error != nil || result.RowsAffected == 0 {
		return coverage, result.Error
	}
	coverage.Effective = strings.TrimPrefix(row.Effective, obstacleReleasePrefix)
	coverage.FreshUntil = &row.FreshUntil
	switch {
	case !row.Fresh:
		coverage.Status = "stale"
	case !row.CoversRoute:
		coverage.Status = "partial"
	default:
		coverage.Status = "covered"
	}
	return coverage, nil
}
