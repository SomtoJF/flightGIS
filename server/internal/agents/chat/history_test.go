package chat

import (
	"context"
	"encoding/xml"
	"reflect"
	"strings"
	"testing"

	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/model"
)

type historyTestProvider struct {
	types.AIPI
	decide func(types.JevRequest) types.JevResponse
}

func (p historyTestProvider) GetDecisionsCompletion(_ context.Context, req types.JevRequest) (types.JevResponse, error) {
	return p.decide(req), nil
}

func TestFilterHistoryMatches(t *testing.T) {
	messages := []model.Message{
		{MessageText: "Survey runway at 8 am", IsUserMessage: true},
		{MessageText: "The runway cafe opens at 8 am"},
		{MessageText: "Survey runway at 8 am"},
		{MessageText: "Start with the west end of the runway"},
	}
	yes, no, uncertain := 0.9, 0.0, 0.5
	provider := historyTestProvider{decide: func(req types.JevRequest) types.JevResponse {
		if req.Model != historyDecisionsModel || len(req.Questions) != len(messages) {
			t.Fatalf("unexpected decision request: %+v", req)
		}
		state := req.State.(map[string]any)
		candidates := state["candidates"].([]historyCandidate)
		if state["query"] != "Recall the survey plan" || state["searchText"] != "runway" ||
			len(candidates) != len(messages) || !candidates[0].IsUserMessage ||
			candidates[0].MessageText != messages[0].MessageText {
			t.Fatalf("unexpected decision state: %+v", state)
		}
		question := req.Questions[candidates[2].ID]
		if question.Type != "noul" || !strings.Contains(question.Instructions, "80%") {
			t.Fatalf("missing duplicate instructions: %+v", question)
		}
		return types.JevResponse{Answers: map[string]types.JevAnswer{
			"match_3": {Value: &yes},
			"match_2": {Noul: &no},
			"match_1": {Noul: &uncertain},
			"match_0": {Noul: &yes},
		}}
	}}
	got, err := filterHistoryMatches(t.Context(), provider, "Recall the survey plan", "runway", messages)
	want := []model.Message{messages[0], messages[3]}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("filtered messages = %+v, %v", got, err)
	}
}

func TestFilterHistoryMatchesEmptyOrInvalid(t *testing.T) {
	got, err := filterHistoryMatches(t.Context(), nil, "find a runway", "runway", nil)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty search = %+v, %v", got, err)
	}

	keep, drop, invalid := 1.0, 0.0, 1.1
	for _, tc := range []struct {
		name    string
		answer  types.JevAnswer
		wantErr bool
	}{
		{"all rejected", types.JevAnswer{Noul: &drop}, false},
		{"missing answer", types.JevAnswer{}, true},
		{"invalid score", types.JevAnswer{Noul: &invalid}, true},
		{"invalid type", types.JevAnswer{Type: "choice", Noul: &keep}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := historyTestProvider{decide: func(types.JevRequest) types.JevResponse {
				return types.JevResponse{Answers: map[string]types.JevAnswer{"match_0": tc.answer}}
			}}
			got, err := filterHistoryMatches(t.Context(), provider, "find a runway", "runway", []model.Message{{MessageText: "runway"}})
			if (err != nil) != tc.wantErr || (got == nil) != tc.wantErr || len(got) != 0 {
				t.Fatalf("filtered messages = %+v, %v", got, err)
			}
		})
	}
}

func TestSearchHistoryRequiresQueryAndSearchText(t *testing.T) {
	for _, arguments := range []string{
		`{"searchText":"runway"}`,
		`{"query":"  ","searchText":"runway"}`,
		`{"query":"Find a runway","searchText":"  "}`,
	} {
		result, err := (History{}).call(t.Context(), nil, types.ToolCall{Name: searchTool, Arguments: arguments})
		if err != nil || result != toolError("Invalid history tool arguments") {
			t.Fatalf("search with %s = %q, %v", arguments, result, err)
		}
	}
}

func TestHistoryPromptTemplatesRenderXML(t *testing.T) {
	for _, prompt := range []string{startPrompt, replyPrompt, searchDescription, rangeDescription, relevanceInstructions, relevanceKeepCriterion, relevanceDropCriterion} {
		var doc struct{ XMLName xml.Name }
		if err := xml.Unmarshal([]byte(prompt), &doc); err != nil {
			t.Fatalf("invalid XML prompt %q: %v", prompt, err)
		}
	}
	if !strings.Contains(startPrompt, "<title>") || strings.Contains(replyPrompt, "<title>") ||
		strings.Contains(startPrompt, "<tool_rules>") || !strings.Contains(replyPrompt, "<tool_rules>") {
		t.Fatal("start and reply prompts have incorrect instructions")
	}
}
