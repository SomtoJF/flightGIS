package weather

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/somtoJF/flightGIS/internal/model"
)

func TestOpenMeteoBatchAndMissingHour(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		for key, want := range map[string]string{"latitude": "6.625,6.375", "longitude": "3.375,3.375",
			"models": "gfs_seamless", "elevation": "nan,nan", "apikey": "fixture", "wind_speed_unit": "ms",
			"start_hour": "2026-12-10T10:00", "end_hour": "2026-12-10T11:00"} {
			if query.Get(key) != want {
				t.Errorf("%s = %q, want %q", key, query.Get(key), want)
			}
		}
		hours := map[string]any{"time": []string{"2026-12-10T10:00", "2026-12-10T11:00"}}
		for _, key := range fields {
			hours[key] = []any{2, 2}
		}
		hours["wind_speed_120m"] = []any{11, nil}
		hours["weather_code"] = []any{95, 95}
		first := map[string]any{"latitude": 6.6189, "longitude": 3.3984, "hourly": hours}
		second := map[string]any{"latitude": 6.3846, "longitude": 3.3984, "hourly": hours}
		if err := json.NewEncoder(w).Encode([]any{first, second}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	start := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	result, err := NewOpenMeteo(server.URL, "fixture").Forecast(t.Context(), []model.Coordinates{
		{Lat: 6.625, Lng: 3.375}, {Lat: 6.375, Lng: 3.375},
	}, start, start.Add(time.Hour))
	if err != nil || len(result) != 2 || len(result[0].Hours) != 1 || len(result[1].Hours) != 1 {
		t.Fatalf("forecast = %+v, error = %v", result, err)
	}
	if result[0].GridCenter.Lat != 6.6189 || result[1].GridCenter.Lat != 6.3846 ||
		result[0].Hours[0].Wind120m.SpeedMps != 11 || result[0].Hours[0].WeatherCode != 95 ||
		result[0].Source.RetrievedAt.IsZero() {
		t.Fatalf("forecast sample or source lost: %+v", result)
	}
}

func TestForecastTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	client := NewOpenMeteo(server.URL, "fixture")
	client.http.Timeout = 25 * time.Millisecond
	start := time.Now().UTC().Truncate(time.Hour)
	_, err := client.Forecast(t.Context(), []model.Coordinates{{Lat: 6.5, Lng: 3.5}}, start, start)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}

func TestLiveLagosForecast(t *testing.T) {
	if os.Getenv("OPEN_METEO_SMOKE") != "1" {
		t.Skip("set OPEN_METEO_SMOKE=1 for the live forecast")
	}
	start := time.Now().UTC().Truncate(time.Hour)
	forecast, err := NewOpenMeteo("", "").Forecast(t.Context(), []model.Coordinates{
		{Lat: 6.625, Lng: 3.375}, {Lat: 6.375, Lng: 3.375},
	}, start, start.Add(time.Hour))
	if err != nil || len(forecast) != 2 || len(forecast[0].Hours) != 2 || len(forecast[1].Hours) != 2 {
		t.Fatalf("Lagos forecast: %+v, %v", forecast, err)
	}
	t.Logf("Lagos forecast grid centers: %+v, %+v", forecast[0].GridCenter, forecast[1].GridCenter)
}
