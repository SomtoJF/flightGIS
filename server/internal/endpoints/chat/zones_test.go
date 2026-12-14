package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	chatagent "github.com/somtoJF/flightGIS/internal/agents/chat"
	"github.com/somtoJF/flightGIS/internal/agents/tools"
	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/airspace"
	"github.com/somtoJF/flightGIS/internal/endpoints/auth"
	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/gorm"
)

func TestZoneQueriesAndReplay(t *testing.T) {
	db, migrations := chatTestDB(t)
	insertZoneFixture(t, db)
	planner := airspace.Planner{DB: db}

	t.Run("boundary, radius and empty catalog results", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			area airspace.ZoneArea
			want []string
		}{
			{"boundary", airspace.ZoneArea{Boundary: json.RawMessage(`{"type":"Polygon","coordinates":[[[3,6],[3.02,6],[3.02,6.02],[3,6.02],[3,6]]]}`)}, []string{"Airport A", "Heliport B"}},
			{"radius", airspace.ZoneArea{Center: model.Coordinates{Lng: 3, Lat: 6}, RadiusMeters: 100}, []string{"Airport A", "Heliport B"}},
			{"empty", airspace.ZoneArea{Center: model.Coordinates{Lng: 3.5, Lat: 6}, RadiusMeters: 100}, []string{}},
			{"whole catalog", airspace.ZoneArea{WholeCatalog: true}, []string{"Airport A", "Airport C", "Heliport B"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				zones, coverage, err := planner.Zones(t.Context(), tc.area)
				names := make([]string, 0, len(zones))
				for _, zone := range zones {
					names = append(names, zone.Name)
				}
				if err != nil || coverage.Status != "stale" || !coverage.Stale || !slices.Equal(names, tc.want) {
					t.Fatalf("names = %v, coverage = %s, err = %v", names, coverage.Status, err)
				}
				if tc.name == "boundary" {
					var full bool
					err = db.Raw(`SELECT ST_Equals(ST_GeomFromGeoJSON(?), geom)
						FROM airspace_keep_out_zones WHERE id_external = ?`, string(zones[0].Geometry), zones[0].ID).Scan(&full).Error
					if err != nil || !full {
						t.Fatalf("zone was clipped, err = %v", err)
					}
				}
			})
		}
	})

	t.Run("agent summaries and WebSocket replay", func(t *testing.T) {
		router := gin.New()
		sessions := auth.NewEndpoint(db, "zones-test-secret", false)
		sessions.RegisterRoutes(router)
		agent := chatagent.NewAgent(zoneTestProvider{}, "test-model", tools.NewGeoapify(""), planner)
		NewEndpoint(db, agent, testOrigin).RegisterRoutes(router, sessions.RequireUser)
		server := httptest.NewServer(router)
		t.Cleanup(server.Close)
		client := testSession(t, server.URL, "zone-owner")

		var created chatCreation
		postJSON(t, client, server.URL+"/chats", `{"messageText":"Show zones in Nigeria"}`, 201, &created)
		url := "ws" + strings.TrimPrefix(server.URL, "http") + "/chats/" + created.ChatID.String() + "/messages"
		socket := dialChat(t, url, client, testOrigin, 101)
		initial := readEvent(t, socket, "history").History.Messages
		zones := initial[1].Zones
		if initial[0].Zones != nil || len(zones) != 3 || !strings.Contains(string(zones[0].Geometry), "MultiPolygon") {
			t.Fatalf("missing full polygons: %+v", initial)
		}
		if _, err := uuid.Parse(zones[0].ID); err != nil {
			t.Fatalf("zone ID is not an external UUID: %v", err)
		}

		sendTestMessage(t, socket, "Show zones again")
		readEvent(t, socket, "user_message")
		if live := readEvent(t, socket, "assistant_message").Message; !reflect.DeepEqual(zones, live.Zones) {
			t.Fatalf("live message lost zones: %+v", live)
		}
		sendTestMessage(t, socket, "Name these zones")
		readEvent(t, socket, "user_message")
		if answer := readEvent(t, socket, "assistant_message").Message; answer.MessageText != "Airport A, Airport C, and Heliport B." || answer.Zones != nil {
			t.Fatalf("unexpected follow-up: %+v", answer)
		}
		sendTestMessage(t, socket, "Name the first result")
		readEvent(t, socket, "user_message")
		if answer := readEvent(t, socket, "assistant_message").Message; answer.MessageText != "Found the first zone result." {
			t.Fatalf("unexpected history follow-up: %+v", answer)
		}
		reopened := dialChat(t, url, client, testOrigin, 101)
		saved := readEvent(t, reopened, "history").History.Messages
		if len(saved) != 8 || !reflect.DeepEqual(zones, saved[3].Zones) {
			t.Fatalf("reconnected transcript lost zones: %+v", saved)
		}
	})

	if err := migrations.Steps(-4); err != nil || db.Migrator().HasColumn(&model.Message{}, "zones") {
		t.Fatalf("zone migration did not roll back: %v", err)
	}
}

type zoneTestProvider struct{ testProvider }

func (zoneTestProvider) GetCompletion(_ context.Context, request types.AIPIRequest) (types.AIPIResponse, error) {
	last := request.Messages[len(request.Messages)-1]
	if last.Content == "Name the first result" {
		return types.AIPIResponse{ToolCalls: []types.ToolCall{{ID: "history", Name: "GetChatHistoryRange", Arguments: `{"start":0,"limit":2}`}}}, nil
	}
	if last.Role == "tool" {
		if last.ToolCallID == "history" {
			if !strings.Contains(last.Content, `"name":"Airport A"`) || strings.Contains(last.Content, `"geometry"`) {
				return types.AIPIResponse{}, fmt.Errorf("unexpected history zone summary: %s", last.Content)
			}
			return types.AIPIResponse{Content: `{"reply":"Found the first zone result.","suggestions":null}`}, nil
		}
		for _, fragment := range []string{`"name":"Airport A"`, `"kind":"keep_out"`, `"source":"Fixture"`, `"status":"stale"`} {
			if !strings.Contains(last.Content, fragment) || strings.Contains(last.Content, `"geometry"`) {
				return types.AIPIResponse{}, fmt.Errorf("unexpected zone summary: %s", last.Content)
			}
		}
		return types.AIPIResponse{Content: `{"title":"Nigeria buffers","reply":"Select Show zones.","suggestions":null}`}, nil
	}
	if last.Content == "Name these zones" {
		_, data, ok := strings.Cut(request.SystemMessage, "Most recent saved zone result (JSON data): ")
		if !ok || !strings.Contains(data, "Heliport B") || strings.Contains(data, `"geometry"`) {
			return types.AIPIResponse{}, fmt.Errorf("unexpected saved zone summary: %s", data)
		}
		return types.AIPIResponse{Content: `{"reply":"Airport A, Airport C, and Heliport B.","suggestions":null}`}, nil
	}
	return types.AIPIResponse{ToolCalls: []types.ToolCall{{ID: "zones", Name: "GetAirspaceZones", Arguments: `{"place":"Nigeria"}`}}}, nil
}

func insertZoneFixture(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, query := range []string{
		`INSERT INTO airspace_source_records (source, feature_id, country, name, kind, properties, geom, deleted_at)
		SELECT 'Fixture', name, 'NG', name, 'airport', '{}', ST_SetSRID(ST_MakePoint(lng,6),4326),
			CASE WHEN name='Deleted source' THEN now() END
		FROM (VALUES ('Airport A',3.0),('Heliport B',3.001),('Airport C',4.0),('Deleted source',3.0),('Deleted zone',3.0)) fixtures(name,lng)`,
		`INSERT INTO airspace_keep_out_zones (source_record_id, vertical_reference, floor_ft, geom, deleted_at)
		SELECT id, 'AGL', 0, ST_Multi(ST_MakeEnvelope(ST_X(geom)-0.01,5.99,ST_X(geom)+0.01,6.01,4326)),
			CASE WHEN name='Deleted zone' THEN now() END
		FROM airspace_source_records`,
		`INSERT INTO airspace_dataset_coverage (source, country, csv_sha256, csv_version, csv_retrieved_at, boundary_sha256,
			boundary_version, boundary_retrieved_at, fresh_until, record_count, heliport_count, closed_count, zone_count, geom, dataset_type)
		VALUES ('Fixture','NG','sha','fixture',now(),'sha','fixture',now(),now()-interval '1 day',5,1,0,5,
			ST_Multi(ST_MakeEnvelope(2,5,5,7,4326)), 'airport_inventory')`,
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
}
