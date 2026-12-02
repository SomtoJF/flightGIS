package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/somtoJF/flightGIS/internal/agents/tools"
	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/airspace"
	"github.com/somtoJF/flightGIS/internal/model"
)

const (
	DefaultModel = "openai/gpt-6-luna"
	maxRounds    = 6
	maxToolCalls = 8
)

type Agent struct {
	provider types.AIPI
	model    string
	geo      tools.Geoapify
	planner  airspace.Planner
}

type Turn struct {
	tools.RouteTurn `json:"-"`
	Title           string              `json:"title"`
	Reply           string              `json:"reply"`
	Suggestions     []string            `json:"suggestions"`
	Zones           model.AirspaceZones `json:"zones,omitzero"`
}

func NewAgent(provider types.AIPI, model string, geo tools.Geoapify, planner airspace.Planner) *Agent {
	if strings.TrimSpace(model) == "" {
		model = DefaultModel
	}
	return &Agent{provider: provider, model: model, geo: geo, planner: planner}
}

func (a *Agent) Start(ctx context.Context, prompt string) (Turn, error) {
	request := a.request([]types.Message{{Role: "user", Content: prompt}}, true)
	return a.run(ctx, request, tools.ChatHistory{}, tools.RouteState{}, true)
}

func (a *Agent) Reply(ctx context.Context, prompt string, history tools.ChatHistory, route tools.RouteState) (Turn, error) {
	messages, err := history.Recent(ctx)
	if err != nil {
		return Turn{}, fmt.Errorf("load recent messages: %w", err)
	}
	request := a.request(append(messages, types.Message{Role: "user", Content: prompt}), false)
	request.Tools = append(request.Tools, tools.ChatHistoryDefinitions()...)
	state, err := json.Marshal(route)
	if err != nil {
		return Turn{}, err
	}
	request.SystemMessage += "\nCurrent server endpoint state (JSON data): " + string(state)
	latestZones, err := history.LatestZones(ctx)
	if err != nil {
		return Turn{}, fmt.Errorf("load latest zone result: %w", err)
	}
	if latestZones != "" {
		request.SystemMessage += "\nMost recent saved zone result (JSON data): " + latestZones
	}
	return a.run(ctx, request, history, route, false)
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
		Tools:          tools.RouteDefinitions(),
		ToolChoice:     "auto",
	}
}

func (a *Agent) run(ctx context.Context, request types.AIPIRequest, history tools.ChatHistory, state tools.RouteState, first bool) (Turn, error) {
	callsUsed := 0
	route := tools.NewRouteTools(a.geo, state).WithPlanner(a.planner)
	for range maxRounds {
		response, err := a.provider.GetCompletion(ctx, request)
		if err != nil {
			return Turn{}, fmt.Errorf("chat completion: %w", err)
		}
		if len(response.ToolCalls) == 0 {
			turn, err := parseTurn(response.Content, first)
			turn.RouteTurn = route.Turn
			turn.Zones = route.Zones
			return turn, err
		}
		callsUsed += len(response.ToolCalls)
		if callsUsed > maxToolCalls {
			return Turn{}, errors.New("too many chat tool calls")
		}
		request.Messages = append(request.Messages, types.Message{
			Role: "assistant", Content: response.Content, ToolCalls: response.ToolCalls,
		})
		for _, call := range response.ToolCalls {
			if call.ID == "" {
				return Turn{}, errors.New("chat tool call missing ID")
			}
			result, handled, err := route.Call(ctx, call)
			if !handled {
				if first {
					return Turn{}, errors.New("unexpected initial chat tool call")
				}
				result, err = history.Call(ctx, a.provider, call)
			}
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
	properties := map[string]any{
		"reply": map[string]string{"type": "string"},
		"suggestions": map[string]any{
			"type":  []string{"array", "null"},
			"items": map[string]string{"type": "string"},
		},
	}
	required := []string{"reply", "suggestions"}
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
	var suggestions []string
	for _, suggestion := range turn.Suggestions {
		suggestion = strings.TrimSpace(suggestion)
		if suggestion != "" && !slices.Contains(suggestions, suggestion) {
			suggestions = append(suggestions, suggestion)
		}
	}
	turn.Suggestions = suggestions
	return turn, nil
}
