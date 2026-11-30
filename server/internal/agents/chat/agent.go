package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/somtoJF/flightGIS/internal/agents/tools"
	"github.com/somtoJF/flightGIS/internal/aipi/types"
)

const (
	DefaultModel = "openai/gpt-6-luna"
	maxRounds    = 6
	maxToolCalls = 8
)

type Agent struct {
	provider types.AIPI
	model    string
}

type Turn struct {
	Title string `json:"title"`
	Reply string `json:"reply"`
}

func NewAgent(provider types.AIPI, model string) *Agent {
	if strings.TrimSpace(model) == "" {
		model = DefaultModel
	}
	return &Agent{provider: provider, model: model}
}

func (a *Agent) Start(ctx context.Context, prompt string) (Turn, error) {
	request := a.request([]types.Message{{Role: "user", Content: prompt}}, true)
	return a.run(ctx, request, tools.ChatHistory{}, true)
}

func (a *Agent) Reply(ctx context.Context, prompt string, history tools.ChatHistory) (Turn, error) {
	messages, err := history.Recent(ctx)
	if err != nil {
		return Turn{}, fmt.Errorf("load recent messages: %w", err)
	}
	request := a.request(append(messages, types.Message{Role: "user", Content: prompt}), false)
	request.Tools = tools.ChatHistoryDefinitions()
	request.ToolChoice = "auto"
	return a.run(ctx, request, history, false)
}

func (a *Agent) request(messages []types.Message, first bool) types.AIPIRequest {
	maxTokens := 2400
	prompt := replyPrompt
	if first {
		prompt = startPrompt
	}
	return types.AIPIRequest{
		Model:          a.model,
		SystemMessage:  prompt,
		Messages:       messages,
		MaxTokens:      &maxTokens,
		ResponseSchema: replySchema(first),
	}
}

func (a *Agent) run(ctx context.Context, request types.AIPIRequest, history tools.ChatHistory, first bool) (Turn, error) {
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
			result, err := history.Call(ctx, a.provider, call)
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
