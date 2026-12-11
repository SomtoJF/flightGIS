package chat

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/somtoJF/flightGIS/internal/agents/tools"
	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/airspace"
)

func TestWebSearchToolRegistrationAndDispatch(t *testing.T) {
	provider := webDispatchProvider{t: t}
	agent := NewAgent(provider, "test-model", tools.Geoapify{}, airspace.Planner{})
	for _, first := range []bool{true, false} {
		request := agent.request(nil, first)
		if slices.ContainsFunc(request.Tools, isWebSearch) || strings.Contains(request.SystemMessage, "<web_search>") {
			t.Fatal("WebSearch exposed with no key")
		}
	}
	agent.WithWebSearch(tools.NewWebSearch("test-key"))
	for _, first := range []bool{true, false} {
		request := agent.request([]types.Message{{Role: "user", Content: "Search specs"}}, first)
		if !slices.ContainsFunc(request.Tools, isWebSearch) || !strings.Contains(request.SystemMessage, "<web_search>") {
			t.Fatalf("WebSearch missing from request, first=%t", first)
		}
		turn, err := agent.run(t.Context(), request, tools.ChatHistory{}, tools.RouteState{}, first)
		if err != nil || turn.Reply != "No evidence." {
			t.Fatalf("unexpected turn: %+v (%v)", turn, err)
		}
	}
}

func isWebSearch(definition types.ToolDefinition) bool { return definition.Name == tools.WebSearchTool }

type webDispatchProvider struct{ t *testing.T }

func (p webDispatchProvider) GetCompletion(_ context.Context, request types.AIPIRequest) (types.AIPIResponse, error) {
	last := request.Messages[len(request.Messages)-1]
	if last.Role == "user" {
		return types.AIPIResponse{ToolCalls: []types.ToolCall{
			{ID: "search", Name: tools.WebSearchTool, Arguments: `{"searchTerm":"","query":"Cruise airspeed"}`},
		}}, nil
	}
	if last.Role != "tool" || last.ToolCallID != "search" || last.Content != `{"status":"no_evidence","answer":"","sources":[]}` {
		p.t.Fatalf("unexpected tool result: %+v", last)
	}
	return types.AIPIResponse{Content: `{"title":"Specs","reply":"No evidence. [[web-1-1]]","suggestions":null}`}, nil
}

func (webDispatchProvider) GetDecisionsCompletion(context.Context, types.JevRequest) (types.JevResponse, error) {
	panic("invalid arguments should skip the decider")
}

func TestParseTurnSuggestions(t *testing.T) {
	for _, test := range []struct {
		name   string
		field  string
		wanted []string
	}{
		{name: "omitted"},
		{name: "null", field: `,"suggestions":null`},
		{name: "empty", field: `,"suggestions":[]`},
		{name: "blank", field: `,"suggestions":[" "]`},
		{name: "present", field: `,"suggestions":[" Check the map ","Check the map","Review the plan"]`, wanted: []string{"Check the map", "Review the plan"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, first := range []bool{true, false} {
				content := `{"reply":"Ready"`
				if first {
					content += `,"title":"Survey"`
				}
				turn, err := parseTurn(content+test.field+"}", first)
				if err != nil || turn.Reply != "Ready" || !slices.Equal(turn.Suggestions, test.wanted) ||
					(test.wanted == nil && turn.Suggestions != nil) {
					t.Fatalf("first=%t: got %+v, err=%v", first, turn, err)
				}
			}
		})
	}
}

func TestWebSearchReservesFinalReplyTime(t *testing.T) {
	agent := NewAgent(nil, "", tools.Geoapify{}, airspace.Planner{}).WithWebSearch(tools.NewWebSearch("test"))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	result, err := agent.callTool(ctx, nil, tools.ChatHistory{}, agent.search.NewTurn(), types.ToolCall{Name: tools.WebSearchTool, Arguments: `{"searchTerm":"club","query":"visitor rules"}`}, true)
	if err != nil || ctx.Err() != nil || result != `{"status":"unavailable","answer":"","sources":[]}` {
		t.Fatalf("late search: %s (%v)", result, err)
	}
}
