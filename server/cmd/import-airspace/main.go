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
	var snapshot airspace.Snapshot
	manifest := flag.String("manifest", "", "Path to a checksummed catalog manifest")
	retire := flag.String("retire-dataset", "", "Retire a first-load dataset for -country")
	flag.StringVar(&snapshot.Country, "country", "", "OurAirports ISO alpha-2 country code")
	csvPath := flag.String("csv", "", "Path to the full country CSV")
	boundaryPath := flag.String("coverage", "", "Path to the ADM0 GeoJSON")
	flag.StringVar(&snapshot.CSVVersion, "csv-version", "", "Airport source version or content identifier")
	flag.StringVar(&snapshot.BoundaryAttribution, "coverage-attribution", "", "Boundary attribution")
	flag.StringVar(&snapshot.BoundaryVersion, "coverage-version", "", "Boundary source version")
	csvDate := flag.String("csv-retrieved", "", "CSV retrieval date (YYYY-MM-DD or RFC3339)")
	boundaryDate := flag.String("coverage-retrieved", "", "GeoJSON retrieval date (YYYY-MM-DD or RFC3339)")
	flag.DurationVar(&snapshot.FreshFor, "fresh-for", 30*24*time.Hour, "Freshness window from CSV retrieval, e.g. 720h")
	flag.BoolVar(&snapshot.DryRun, "dry-run", false, "Fully validate and roll back")
	flag.Parse()

	if *manifest != "" || *retire != "" {
		var invalid bool
		flag.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "manifest", "retire-dataset", "country", "dry-run":
			default:
				invalid = true
			}
		})
		if invalid || (*manifest != "" && (*retire != "" || snapshot.Country != "")) {
			return errors.New("use -manifest, -retire-dataset with -country, or the airport CSV flags")
		}
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return err
	}
	pool, err := db.DB()
	if err != nil {
		return err
	}
	defer pool.Close()
	if *manifest != "" {
		report, err := airspace.ImportManifest(ctx, db, *manifest, snapshot.DryRun)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(report)
	}
	if *retire != "" {
		return airspace.RetireManifestDataset(ctx, db, *retire, snapshot.Country, snapshot.DryRun)
	}
	if snapshot.CSV, err = os.ReadFile(*csvPath); err != nil {
		return err
	}
	if snapshot.Boundary, err = os.ReadFile(*boundaryPath); err != nil {
		return err
	}
	if snapshot.CSVRetrieved, err = parseDate(*csvDate); err != nil {
		return fmt.Errorf("csv-retrieved: %w", err)
	}
	if snapshot.BoundaryRetrieved, err = parseDate(*boundaryDate); err != nil {
		return fmt.Errorf("coverage-retrieved: %w", err)
	}
	report, err := airspace.Import(ctx, db, snapshot)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(report)
}

func parseDate(value string) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed, nil
	}
	return time.Parse(time.DateOnly, value)
}
