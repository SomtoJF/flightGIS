package airspace

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestUKObstacleFootprints(t *testing.T) {
	payload := []byte(`<AIXMBasicMessage xmlns="http://www.aixm.aero/schema/5.1/message"
		xmlns:xlink="http://www.w3.org/1999/xlink">
		<hasMember><ObstacleArea><timeSlice><ObstacleAreaTimeSlice>
		  <type>AREA1</type><obstacle xlink:href="#urn:uuid:196628e1-ebad-4909-9007-13d1b13b0c10"/>
		</ObstacleAreaTimeSlice></timeSlice></ObstacleArea></hasMember>
		<hasMember><VerticalStructure><identifier>196628e1-ebad-4909-9007-13d1b13b0c10</identifier>
		<timeSlice><VerticalStructureTimeSlice><interpretation>BASELINE</interpretation>
		<name>Fixture Tower</name><type>TOWER</type>
		<part><VerticalStructurePart><horizontalProjection_surface>
		<ElevatedSurface srsName="urn:ogc:def:crs:EPSG::4326">
		<patches><PolygonPatch><exterior><LinearRing>
		<posList>51.48 -1.55 51.48 -1.56 51.49 -1.56 51.48 -1.55</posList>
		</LinearRing></exterior></PolygonPatch></patches>
		<horizontalAccuracy uom="FT">300</horizontalAccuracy>
		</ElevatedSurface></horizontalProjection_surface></VerticalStructurePart></part>
		</VerticalStructureTimeSlice></timeSlice></VerticalStructure></hasMember>
		</AIXMBasicMessage>`)
	message, err := parseObstacleMessage(payload)
	if err != nil {
		t.Fatal(err)
	}
	record, err := obstacleGeometry(nil, message.Structures[0])
	if err != nil {
		t.Fatal(err)
	}
	part := record.Parts[0]
	if !strings.Contains(string(part.Geometry), "MultiPolygon") || part.BufferMeters < 91.44 {
		t.Fatalf("footprint or accuracy missing: %+v", part)
	}
	if buffer, err := obstacleBuffer(aixmMeasure{}); err != nil || buffer < 50 {
		t.Fatalf("minimum buffer %v, %v", buffer, err)
	}
}

func TestImportedUKObstacleCoverage(t *testing.T) {
	dsn := os.Getenv("UK_OBSTACLE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("UK_OBSTACLE_TEST_DATABASE_URL with the Area 1 snapshot is required")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	direct := []point{{-1.562, 51.4849028}, {-1.556, 51.4849028}}

	before, err := queryObstacleCoverage(db, direct)
	if err != nil || before.Effective == "" || before.FreshUntil == nil {
		t.Fatalf("missing snapshot coverage: %+v, %v", before, err)
	}
	options := UKSnapshot{Archive: []byte("invalid archive"), BoundaryVersion: "fixture",
		Effective: time.Now().Add(-time.Hour), Retrieved: time.Now(),
		FreshUntil: time.Now().Add(time.Hour), BoundaryRetrieved: time.Now()}
	if _, err := ImportUKObstacles(t.Context(), db, options); err == nil {
		t.Fatal("invalid replacement snapshot accepted")
	}
	after, err := queryObstacleCoverage(db, direct)
	if err != nil || after.Effective != before.Effective || !after.FreshUntil.Equal(*before.FreshUntil) {
		t.Fatalf("failed refresh replaced coverage: %+v, %v", after, err)
	}
	rollback := errors.New("rollback fixture")
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE airspace_dataset_coverage SET fresh_until=now()-interval '1 hour' WHERE source=?", obstacleSource).Error; err != nil {
			return err
		}
		request := terrainRequest(direct...)
		request.Options.ExtraClearanceMeters = 20
		var clearanceAlt float64 = 180
		request.Options.AltitudeFt = &clearanceAlt
		result, err := (Planner{DB: tx, Terrain: patchedTerrain()}).Compute(t.Context(), request)
		if err != nil {
			return err
		}
		if result.Obstacles.Status != "stale" || result.Terrain.Status != "checked" ||
			!slices.ContainsFunc(result.DetourReasons, func(reason model.RouteDetourReason) bool {
				return reason.Kind == "obstacle" && strings.Contains(reason.Name, "UK0230A060F")
			}) {
			t.Fatalf("stale obstacle snapshot must still route around tower: %+v", result)
		}
		if slices.ContainsFunc(result.Coverage.Datasets, func(ds model.CoverageDataset) bool { return ds.Source == obstacleSource }) {
			t.Fatal("obstacle coverage was counted as airspace coverage")
		}
		outside, err := queryObstacleCoverage(tx, []point{{2.25, 48.85}, {2.35, 48.85}})
		if err != nil || outside.Status != "unavailable" {
			t.Fatalf("outside Area 1 coverage: %+v, %v", outside, err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
