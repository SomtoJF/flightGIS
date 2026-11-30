package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/somtoJF/flightGIS/internal/aipi/types"
)

const (
	DefaultModel = "openai/gpt-6-luna"
	maxRounds    = 6
	maxToolCalls = 8

	systemPrompt = "You are FlightGIS, a drone flight planning assistant. Help with survey planning, preflight checklists, and reviewing flight plans. Ask for missing details when they affect the answer. Distinguish general guidance from verified local conditions. Use chat history tools when earlier conversation is relevant."
)

type completionProvider interface {
	GetCompletion(context.Context, types.AIPIRequest) (types.AIPIResponse, error)
}

type Agent struct {
	provider completionProvider
	model    string
}

type Turn struct {
	Title string `json:"title"`
	Reply string `json:"reply"`
}

func NewAgent(provider completionProvider, model string) *Agent {
	if strings.TrimSpace(model) == "" {
		model = DefaultModel
	}
	return &Agent{provider: provider, model: model}
}

func (a *Agent) Start(ctx context.Context, prompt string) (Turn, error) {
	request := a.request([]types.Message{{Role: "user", Content: prompt}})
	request.SystemMessage += " Generate a concise chat title that reflects the initial question and the reply you provide."
	request.ResponseSchema = replySchema(true)
	return a.run(ctx, request, History{}, true)
}

func (a *Agent) Reply(ctx context.Context, prompt string, history History) (Turn, error) {
	messages, err := history.recent(ctx)
	if err != nil {
		return Turn{}, fmt.Errorf("load recent messages: %w", err)
	}
	request := a.request(append(messages, types.Message{Role: "user", Content: prompt}))
	request.ResponseSchema = replySchema(false)
	request.Tools = historyTools()
	request.ToolChoice = "auto"
	return a.run(ctx, request, history, false)
}

func (a *Agent) request(messages []types.Message) types.AIPIRequest {
	maxTokens := 2400
	return types.AIPIRequest{
		Model:         a.model,
		SystemMessage: systemPrompt,
		Messages:      messages,
		MaxTokens:     &maxTokens,
	}
}

func (a *Agent) run(ctx context.Context, request types.AIPIRequest, history History, first bool) (Turn, error) {
	callsUsed := 0
	for range maxRounds {
		response, err := a.provider.GetCompletion(ctx, request)
		if err != nil {
			return Turn{}, fmt.Errorf("chat completion: %w", err)
		}
		if len(response.ToolCalls) == 0 {
			return parseTurn(response.Content, first)
		}
		callsUsed += len(response.ToolCalls)
		if first || callsUsed > maxToolCalls {
			return Turn{}, errors.New("unexpected chat history tool calls")
		}
		request.Messages = append(request.Messages, types.Message{
			Role: "assistant", Content: response.Content, ToolCalls: response.ToolCalls,
		})
		for _, call := range response.ToolCalls {
			if call.ID == "" {
				return Turn{}, errors.New("chat history tool call missing ID")
			}
			result, err := history.call(ctx, call)
			if err != nil {
				return Turn{}, err
			}
			request.Messages = append(request.Messages, types.Message{
				Role: "tool", ToolCallID: call.ID, Content: result,
			})
		}
	}
	return Turn{}, errors.New("chat agent exceeded its completion limit")
}

func replySchema(first bool) map[string]any {
	properties := map[string]any{"reply": map[string]string{"type": "string"}}
	required := []string{"reply"}
	if first {
		properties["title"] = map[string]string{"type": "string"}
		required = append(required, "title")
	}
	return map[string]any{
		"type": "object", "properties": properties, "required": required, "additionalProperties": false,
	}
}

func parseTurn(content string, first bool) (Turn, error) {
	var turn Turn
	if err := json.Unmarshal([]byte(content), &turn); err != nil {
		return Turn{}, fmt.Errorf("decode chat response: %w", err)
	}
	turn.Reply = strings.TrimSpace(turn.Reply)
	turn.Title = strings.TrimSpace(turn.Title)
	if turn.Reply == "" || (first && turn.Title == "") {
		return Turn{}, errors.New("chat response missing required content")
	}
	return turn, nil
}
