package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"time"

	"github.com/somtoJF/flightGIS/internal/airspace"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	var snapshot airspace.UKSnapshot
	obstacles := flag.Bool("obstacles", false, "Import the NATS ENR 5.4 Area 1 obstacle catalog")
	archive := flag.String("aixm", "", "NATS AIXM ZIP containing XML and publisher checksum")
	boundary := flag.String("coverage", "", "UK ADM0 GeoJSON")
	flag.StringVar(&snapshot.BoundaryVersion, "coverage-version", "", "Pinned boundary version")
	effective := flag.String("effective", "", "Release effective date (YYYY-MM-DD)")
	freshUntil := flag.String("fresh-until", "", "Next AIRAC effective date (YYYY-MM-DD)")
	retrieved := flag.String("retrieved", "", "Archive retrieval date (YYYY-MM-DD)")
	boundaryRetrieved := flag.String("coverage-retrieved", "", "Boundary retrieval date (YYYY-MM-DD)")
	flag.BoolVar(&snapshot.DryRun, "dry-run", false, "Fully validate and roll back")
	flag.Parse()

	for _, input := range []struct {
		name, value string
		target      *time.Time
	}{
		{"effective", *effective, &snapshot.Effective},
		{"fresh-until", *freshUntil, &snapshot.FreshUntil},
		{"retrieved", *retrieved, &snapshot.Retrieved},
		{"coverage-retrieved", *boundaryRetrieved, &snapshot.BoundaryRetrieved},
	} {
		date, err := time.Parse(time.DateOnly, input.value)
		if err != nil {
			return fmt.Errorf("%s: %w", input.name, err)
		}
		*input.target = date
	}

	var err error
	snapshot.Archive, err = os.ReadFile(*archive)
	if err != nil {
		return fmt.Errorf("read AIXM archive: %w", err)
	}
	snapshot.Boundary, err = os.ReadFile(*boundary)
	if err != nil {
		return fmt.Errorf("read coverage: %w", err)
	}

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.New(log.Default(), logger.Config{
		SlowThreshold: time.Second, LogLevel: logger.Warn, ParameterizedQueries: true,
	})})
	if err != nil {
		return err
	}
	pool, err := db.DB()
	if err != nil {
		return err
	}
	defer pool.Close()
	importSnapshot := airspace.ImportUK
	if *obstacles {
		importSnapshot = airspace.ImportUKObstacles
	}
	report, err := importSnapshot(ctx, db, snapshot)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(report)
}
