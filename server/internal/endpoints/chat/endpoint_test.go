package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/gin-gonic/gin"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/google/uuid"
	chatagent "github.com/somtoJF/flightGIS/internal/agents/chat"
	"github.com/somtoJF/flightGIS/internal/agents/tools"
	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/airspace"
	"github.com/somtoJF/flightGIS/internal/endpoints/auth"
	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const testOrigin = "http://localhost:3000"

func TestChatLifecycle(t *testing.T) {
	db, migrations := chatTestDB(t)
	router := gin.New()
	sessions := auth.NewEndpoint(db, "test-secret", false)
	sessions.RegisterRoutes(router)
	agent := chatagent.NewAgent(testProvider{}, "test-model", tools.NewGeoapify(""), airspace.Planner{})
	NewEndpoint(db, agent, testOrigin).RegisterRoutes(router, sessions.RequireUser)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	owner := testSession(t, server.URL, "owner")
	other := testSession(t, server.URL, "other")
	postJSON(t, http.DefaultClient, server.URL+"/chats", `{"messageText":"runway survey"}`, 401, nil)
	postJSON(t, owner, server.URL+"/chats", `{"messageText":" "}`, 400, nil)
	postJSON(t, owner, server.URL+"/chats", `{"messageText":"fail"}`, 502, nil)
	var count int64
	if err := db.Model(&model.Chat{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("failed creation left rows: count=%d err=%v", count, err)
	}
	if err := db.Model(&model.Message{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("failed creation left messages: count=%d err=%v", count, err)
	}

	var withoutSuggestions chatCreation
	postJSON(t, other, server.URL+"/chats", `{"messageText":"runway secret"}`, 201, &withoutSuggestions)
	if withoutSuggestions.Suggestions != nil {
		t.Fatalf("unexpected suggestions: %+v", withoutSuggestions.Suggestions)
	}
	var created chatCreation
	postJSON(t, owner, server.URL+"/chats", `{"messageText":"runway survey"}`, 201, &created)
	socketURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/chats/" + created.ChatID.String() + "/messages"
	dialChat(t, socketURL, http.DefaultClient, testOrigin, 401)
	dialChat(t, socketURL, other, testOrigin, 404)
	dialChat(t, socketURL, owner, "http://example.test", 403)
	first := dialChat(t, socketURL, owner, testOrigin, 101)
	history := readEvent(t, first, "history").History
	if history == nil || history.Title != "Survey planning" || len(history.Messages) != 2 ||
		history.Messages[0].MessageText != "runway survey" || history.Messages[1].MessageText != "The runway cafe serves lunch." ||
		len(history.Messages[0].Suggestions) != 0 || len(history.Messages[1].Suggestions) != 0 ||
		history.Messages[0].IdExternal == uuid.Nil || history.Messages[1].IdExternal == uuid.Nil {
		t.Fatalf("unexpected initial history: %+v", history)
	}
	if created.Suggestions == nil || created.Suggestions.MessageID != history.Messages[1].IdExternal ||
		!slices.Equal(created.Suggestions.Prompts, []string{"Plan a survey checklist"}) {
		t.Fatalf("unexpected creation suggestions: %+v", created.Suggestions)
	}
	sendTestMessage(t, first, "check history")
	readEvent(t, first, "user_message")
	if message := readEvent(t, first, "assistant_message").Message; message == nil || message.MessageText != "Found prior messages" ||
		!slices.Equal(message.Suggestions, []string{"Summarize the survey"}) {
		t.Fatalf("unexpected history reply: %+v", message)
	}

	second := dialChat(t, socketURL, owner, testOrigin, 101)
	if history := readEvent(t, second, "history").History; history == nil || len(history.Messages) != 4 ||
		len(history.Messages[1].Suggestions) != 0 || len(history.Messages[3].Suggestions) != 0 {
		t.Fatalf("unexpected reconnected history: %+v", history)
	}
	sendTestMessage(t, first, "first follow-up")
	sendTestMessage(t, second, "second follow-up")
	replies := map[string]bool{}
	for _, conn := range []*websocket.Conn{first, second} {
		readEvent(t, conn, "user_message")
		replies[readEvent(t, conn, "assistant_message").Message.MessageText] = true
	}
	if !replies["Prior messages: 4"] || !replies["Prior messages: 6"] {
		t.Fatalf("concurrent turns used unexpected history: %v", replies)
	}
	sendTestMessage(t, first, "check search recovery")
	readEvent(t, first, "user_message")
	if msg := readEvent(t, first, "assistant_message").Message; msg == nil || msg.MessageText != "Search unavailable, continued with context" || len(msg.Suggestions) != 0 {
		t.Fatalf("unexpected recovery reply: %+v", msg)
	}

	checkChatHistory(t, server.URL, owner, other, created.ChatID)
	checkChatForeignKeys(t, db, created.ChatID)
	var ownsPostGIS bool
	if err := db.Raw("SELECT extnamespace = current_schema()::regnamespace FROM pg_extension WHERE extname = 'postgis'").Row().Scan(&ownsPostGIS); err != nil {
		t.Fatal(err)
	}
	var rollbackErr error
	if ownsPostGIS {
		rollbackErr = migrations.Down()
	} else {
		rollbackErr = migrations.Steps(-2) // Leave the shared PostGIS extension installed.
	}
	if rollbackErr != nil {
		t.Fatalf("roll back migrations: %v", rollbackErr)
	}
}

func checkChatHistory(t *testing.T, base string, owner, other *http.Client, olderID uuid.UUID) {
	t.Helper()
	listURL := base + "/chats"
	pinURL := listURL + "/" + olderID.String() + "/pin"
	var newer struct{ ChatID uuid.UUID }
	postJSON(t, owner, listURL, `{"messageText":"newer survey"}`, 201, &newer)

	requestJSON(t, http.DefaultClient, http.MethodGet, listURL, "", 401, nil)
	requestJSON(t, http.DefaultClient, http.MethodPatch, pinURL, `{"pinned":true}`, 401, nil)
	requestJSON(t, other, http.MethodPatch, pinURL, `{"pinned":true}`, 404, nil)
	requestJSON(t, owner, http.MethodPatch, pinURL, `{}`, 400, nil)

	var list chatList
	requestJSON(t, owner, http.MethodGet, listURL, "", 200, &list)
	if list.Pinned == nil || len(list.Pinned) != 0 || len(list.Unpinned) != 2 ||
		list.Unpinned[0].ExternalID != newer.ChatID || list.Unpinned[1].ExternalID != olderID ||
		list.Unpinned[1].Title != "Survey planning" || list.Unpinned[1].CreatedAt.IsZero() {
		t.Fatalf("unexpected chat list: %+v", list)
	}

	for range 2 {
		requestJSON(t, owner, http.MethodPatch, pinURL, `{"pinned":true}`, 204, nil)
	}
	requestJSON(t, owner, http.MethodGet, listURL, "", 200, &list)
	if len(list.Pinned) != 1 || list.Pinned[0].ExternalID != olderID ||
		len(list.Unpinned) != 1 || list.Unpinned[0].ExternalID != newer.ChatID {
		t.Fatalf("unexpected pinned order: %+v", list)
	}

	requestJSON(t, owner, http.MethodPatch, pinURL, `{"pinned":false}`, 204, nil)
	requestJSON(t, owner, http.MethodGet, listURL, "", 200, &list)
	if len(list.Pinned) != 0 || len(list.Unpinned) != 2 || list.Unpinned[1].ExternalID != olderID {
		t.Fatalf("unexpected unpinned order: %+v", list)
	}
}

type testProvider struct{}

func (testProvider) GetCompletion(_ context.Context, request types.AIPIRequest) (types.AIPIResponse, error) {
	schema, _ := request.ResponseSchema.(map[string]any)
	if properties, ok := schema["properties"].(map[string]any); ok && properties["title"] != nil {
		if request.Messages[0].Content == "fail" {
			return types.AIPIResponse{}, errors.New("provider unavailable")
		}
		if request.Messages[0].Content == "runway survey" {
			return types.AIPIResponse{Content: `{"title":"Survey planning","reply":"The runway cafe serves lunch.","suggestions":["Plan a survey checklist"]}`}, nil
		}
		return types.AIPIResponse{Content: `{"title":"Survey planning","reply":"The runway cafe serves lunch."}`}, nil
	}
	last := request.Messages[len(request.Messages)-1]
	if last.Content == "check history" {
		for _, tool := range request.Tools {
			if tool.Name == "SearchChatHistory" {
				required, _ := tool.Parameters["required"].([]string)
				if request.ToolChoice != "auto" || !slices.Equal(required, []string{"query", "searchText"}) {
					return types.AIPIResponse{}, errors.New("unexpected history tool schema")
				}
			}
		}
		return types.AIPIResponse{ToolCalls: []types.ToolCall{
			{ID: "range", Name: "GetChatHistoryRange", Arguments: `{"start":-1}`},
			{ID: "search", Name: "SearchChatHistory", Arguments: `{"query":"What survey was planned?","searchText":"runway"}`},
		}}, nil
	}
	if last.Content == "check search recovery" {
		return types.AIPIResponse{ToolCalls: []types.ToolCall{
			{ID: "no-matches", Name: "SearchChatHistory", Arguments: `{"query":"Find nonexistent detail","searchText":"xylophone"}`},
			{ID: "search-error", Name: "SearchChatHistory", Arguments: `{"query":"Simulate provider failure","searchText":"runway"}`},
		}}, nil
	}
	if last.Role == "tool" {
		previous := request.Messages[len(request.Messages)-2]
		if last.ToolCallID == "search-error" {
			if previous.ToolCallID != "no-matches" || previous.Content != "[]" ||
				last.Content != `{"error":"Chat history relevance check unavailable"}` {
				return types.AIPIResponse{}, errors.New("unexpected history recovery results")
			}
			return types.AIPIResponse{Content: `{"reply":"Search unavailable, continued with context"}`}, nil
		}
		var rangeResult, searchResult []model.Message
		if previous.ToolCallID != "range" || last.ToolCallID != "search" ||
			json.Unmarshal([]byte(previous.Content), &rangeResult) != nil ||
			json.Unmarshal([]byte(last.Content), &searchResult) != nil ||
			len(rangeResult) != 2 || rangeResult[0].MessageText != "runway survey" || rangeResult[1].MessageText != "The runway cafe serves lunch." ||
			len(searchResult) != 1 || searchResult[0].MessageText != "runway survey" {
			return types.AIPIResponse{}, errors.New("unexpected history results")
		}
		return types.AIPIResponse{Content: `{"reply":"Found prior messages","suggestions":["Summarize the survey"]}`}, nil
	}
	return types.AIPIResponse{Content: fmt.Sprintf(`{"reply":"Prior messages: %d"}`, len(request.Messages)-1)}, nil
}

func (testProvider) GetDecisionsCompletion(_ context.Context, request types.JevRequest) (types.JevResponse, error) {
	state := request.State.(map[string]any)
	if state["query"] == "Simulate provider failure" {
		return types.JevResponse{}, errors.New("decider unavailable")
	}
	data, err := json.Marshal(state["candidates"])
	if err != nil {
		return types.JevResponse{}, err
	}
	var candidates []struct {
		ID          string `json:"id"`
		MessageText string `json:"messageText"`
	}
	if err := json.Unmarshal(data, &candidates); err != nil {
		return types.JevResponse{}, err
	}
	if state["query"] != "What survey was planned?" || state["searchText"] != "runway" ||
		len(candidates) != 2 || candidates[0].MessageText != "runway survey" || candidates[1].MessageText != "The runway cafe serves lunch." {
		return types.JevResponse{}, errors.New("unexpected history candidates")
	}
	keep, drop := 1.0, 0.0
	return types.JevResponse{Answers: map[string]types.JevAnswer{
		candidates[0].ID: {Type: "noul", Noul: &keep},
		candidates[1].ID: {Type: "noul", Noul: &drop},
	}}, nil
}

func chatTestDB(t *testing.T) (*gorm.DB, *migrate.Migrate) {
	t.Helper()
	dsn := os.Getenv("CHAT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CHAT_TEST_DATABASE_URL is required for PostgreSQL integration tests")
	}
	config := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	admin, err := gorm.Open(postgres.Open(dsn), config)
	if err != nil {
		t.Fatal(err)
	}
	schema := "chat_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Error(err)
		}
	})

	address, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := address.Query()
	query.Set("search_path", schema+",public")
	address.RawQuery = query.Encode()
	migrations, err := migrate.New("file://../../../migrations", address.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { migrations.Close() })
	if err := migrations.Up(); err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.Open(address.String()), &gorm.Config{Logger: config.Logger})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return db, migrations
}

func checkChatForeignKeys(t *testing.T, db *gorm.DB, id uuid.UUID) {
	t.Helper()
	if err := db.Create(&model.Chat{UserID: 0}).Error; err == nil {
		t.Fatal("chat accepted a missing owner")
	}
	if err := db.Create(&model.Message{ChatID: 0}).Error; err == nil {
		t.Fatal("message accepted a missing chat")
	}
	var chat model.Chat
	if err := db.Where("id_external = ?", id).First(&chat).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Unscoped().Delete(&model.User{}, chat.UserID).Error; err == nil {
		t.Fatal("hard delete ignored the chat owner foreign key")
	}
	if err := db.Unscoped().Delete(&chat).Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Unscoped().Model(&model.Message{}).Where("chat_id = ?", chat.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("hard delete left chat messages: count=%d err=%v", count, err)
	}
}

func testSession(t *testing.T, base, username string) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	credentials := fmt.Sprintf(`{"username":%q,"password":"test-password"}`, username)
	postJSON(t, client, base+"/signup", credentials, 201, nil)
	postJSON(t, client, base+"/login", credentials, 200, nil)
	return client
}

func postJSON(t *testing.T, client *http.Client, url, body string, status int, result any) {
	t.Helper()
	requestJSON(t, client, http.MethodPost, url, body, status, result)
}

func requestJSON(t *testing.T, client *http.Client, method, url, body string, status int, result any) {
	t.Helper()
	request, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != status {
		t.Fatalf("%s returned %d, want %d", url, response.StatusCode, status)
	}
	if result != nil {
		decoder := json.NewDecoder(response.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(result); err != nil {
			t.Fatal(err)
		}
	}
}

func dialChat(t *testing.T, url string, client *http.Client, origin string, status int) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, response, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPClient: client, HTTPHeader: http.Header{"Origin": {origin}},
	})
	if conn != nil {
		t.Cleanup(func() { conn.CloseNow() })
	}
	if response == nil || response.StatusCode != status || (status == 101 && err != nil) {
		t.Fatalf("dial: response=%v err=%v, want %d", response, err, status)
	}
	return conn
}

func sendTestMessage(t *testing.T, conn *websocket.Conn, message string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := wsjson.Write(ctx, conn, messageRequest{MessageText: message}); err != nil {
		t.Fatal(err)
	}
}

func readEvent(t *testing.T, conn *websocket.Conn, eventType string) socketEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var event socketEvent
	if err := wsjson.Read(ctx, conn, &event); err != nil || event.Type != eventType {
		t.Fatalf("read %s: event=%+v err=%v", eventType, event, err)
	}
	return event
}
