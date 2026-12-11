package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/gorm"
)

const (
	recentLimit = 20
	searchTool  = "SearchChatHistory"
	rangeTool   = "GetChatHistoryRange"
)

type ChatHistory struct {
	db     *gorm.DB
	chatID uint
}

func NewChatHistory(db *gorm.DB, chatID uint) ChatHistory {
	return ChatHistory{db: db, chatID: chatID}
}

func (h ChatHistory) query(ctx context.Context) *gorm.DB {
	return h.db.WithContext(ctx).Model(&model.Message{}).Where("chat_id = ?", h.chatID)
}

func (h ChatHistory) Transcript(ctx context.Context) ([]model.Message, error) {
	messages := []model.Message{}
	err := h.query(ctx).Order("created_at ASC, id ASC").Find(&messages).Error
	return messages, err
}

func (h ChatHistory) Recent(ctx context.Context) ([]types.Message, error) {
	var messages []model.Message
	if err := h.query(ctx).Select("is_user_message", "message_text").Order("created_at DESC, id DESC").Limit(recentLimit).Find(&messages).Error; err != nil {
		return nil, err
	}
	slices.Reverse(messages)
	result := make([]types.Message, 0, len(messages)+1)
	for _, message := range messages {
		role := "assistant"
		if message.IsUserMessage {
			role = "user"
		}
		result = append(result, types.Message{Role: role, Content: message.MessageText})
	}
	return result, nil
}

func (h ChatHistory) LatestZones(ctx context.Context) (string, error) {
	var messages []model.Message
	err := h.query(ctx).Select("id_external", "zones").
		Where("NOT is_user_message AND zones IS NOT NULL").
		Order("created_at DESC, id DESC").Limit(1).Find(&messages).Error
	if err != nil || len(messages) == 0 {
		return "", err
	}
	message := messages[0]
	data, err := json.Marshal(map[string]any{
		"messageId": message.IdExternal, "zones": zoneSummaries(message.Zones), "zoneCount": len(message.Zones),
	})
	return string(data), err
}

func ChatHistoryDefinitions() []types.ToolDefinition {
	return []types.ToolDefinition{
		{
			Name:        searchTool,
			Description: searchDescription,
			Parameters: toolParameters(map[string]any{
				"query":      map[string]any{"type": "string"},
				"searchText": map[string]any{"type": "string"},
				"limit":      map[string]any{"type": "integer", "minimum": 0},
				"offset":     map[string]any{"type": "integer", "minimum": 0},
			}, "query", "searchText"),
		},
		{
			Name:        rangeTool,
			Description: rangeDescription,
			Parameters: toolParameters(map[string]any{
				"start": map[string]any{"type": "integer", "minimum": -1},
				"limit": map[string]any{"type": "integer", "minimum": 0},
			}, "start"),
		},
	}
}

func toolParameters(properties map[string]any, required ...string) map[string]any {
	return map[string]any{
		"type": "object", "properties": properties, "required": required, "additionalProperties": false,
	}
}

func (h ChatHistory) Call(ctx context.Context, provider types.AIPI, call types.ToolCall) (string, error) {
	var result string
	var err error
	switch call.Name {
	case searchTool:
		result, err = h.search(ctx, provider, call.Arguments)
	case rangeTool:
		result, err = encodeHistoryResult(h.readRange(ctx, call.Arguments))
	default:
		return toolError("Unknown history tool"), nil
	}
	if err != nil {
		return "", fmt.Errorf("history tool %s: %w", call.Name, err)
	}
	return result, nil
}

func encodeHistoryResult(messages []model.Message, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if messages == nil {
		return toolError("Invalid history tool arguments"), nil
	}
	summaries := make([]json.RawMessage, 0, len(messages))
	for _, message := range messages {
		zones := message.Zones
		message.Zones = nil
		data, err := json.Marshal(message)
		if err != nil {
			return "", err
		}
		if zones != nil {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(data, &fields); err != nil {
				return "", err
			}
			fields["zones"], err = json.Marshal(zoneSummaries(zones))
			if err != nil {
				return "", err
			}
			fields["zoneCount"] = json.RawMessage(fmt.Sprint(len(zones)))
			data, err = json.Marshal(fields)
			if err != nil {
				return "", err
			}
		}
		summaries = append(summaries, data)
	}
	data, err := json.Marshal(summaries)
	return string(data), err
}

func (h ChatHistory) search(ctx context.Context, provider types.AIPI, arguments string) (string, error) {
	var input struct {
		Query      string `json:"query"`
		SearchText string `json:"searchText"`
		Offset     int    `json:"offset"`
		Limit      int    `json:"limit"`
	}
	if json.Unmarshal([]byte(arguments), &input) != nil || strings.TrimSpace(input.Query) == "" ||
		strings.TrimSpace(input.SearchText) == "" || input.Offset < 0 || input.Limit < 0 {
		return encodeHistoryResult(nil, nil)
	}
	messages := []model.Message{}
	err := h.query(ctx).
		Where("to_tsvector('english', message_text) @@ plainto_tsquery('english', ?)", input.SearchText).
		Order("created_at ASC, id ASC").Offset(input.Offset).Limit(historyLimit(input.Limit)).Find(&messages).Error
	if err != nil {
		return "", err
	}
	filtered, err := filterHistoryMatches(ctx, provider, input.Query, input.SearchText, messages)
	if err != nil {
		return toolError("Chat history relevance check unavailable"), nil
	}
	return encodeHistoryResult(filtered, nil)
}

func (h ChatHistory) readRange(ctx context.Context, arguments string) ([]model.Message, error) {
	var input struct {
		Start *int `json:"start"`
		Limit int  `json:"limit"`
	}
	if json.Unmarshal([]byte(arguments), &input) != nil || input.Start == nil || *input.Start < -1 || input.Limit < 0 {
		return nil, nil
	}
	messages := []model.Message{}
	query := h.query(ctx).Limit(historyLimit(input.Limit))
	if *input.Start == -1 {
		err := query.Order("created_at DESC, id DESC").Find(&messages).Error
		slices.Reverse(messages)
		return messages, err
	}
	err := query.Order("created_at ASC, id ASC").Offset(*input.Start).Find(&messages).Error
	return messages, err
}

func historyLimit(limit int) int {
	if limit == 0 {
		return 10
	}
	return min(limit, 50)
}

func toolError(message string) string {
	data, _ := json.Marshal(map[string]string{"error": message})
	return string(data)
}

func (h ChatHistory) RouteState(ctx context.Context) (RouteState, error) {
	var messages []model.Message
	err := h.query(ctx).
		Select("id_external", "is_user_message", "route_metadata", "start_choices", "end_choices", "start_answer", "end_answer", "endpoint_choices", "endpoint_answers").
		Where("route_metadata IS NOT NULL OR start_answer IS NOT NULL OR end_answer IS NOT NULL OR endpoint_answers IS NOT NULL").
		Order("created_at ASC, id ASC").Find(&messages).Error
	var state RouteState
	for _, message := range messages {
		state.Apply(message)
	}
	return state, err
}
