package chat

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/model"
)

const historyDecisionsModel = "openai/gpt-6-luna-decisions"

type historyCandidate struct {
	ID            string    `json:"id"`
	MessageText   string    `json:"messageText"`
	IsUserMessage bool      `json:"isUserMessage"`
	CreatedAt     time.Time `json:"createdAt"`
}

func filterHistoryMatches(ctx context.Context, provider types.AIPI, query, searchText string, messages []model.Message) ([]model.Message, error) {
	if len(messages) == 0 {
		return []model.Message{}, nil
	}

	candidates := make([]historyCandidate, 0, len(messages))
	questions := make(map[string]types.JevQuestion, len(messages))
	question := types.JevQuestion{
		Type:         "noul",
		Instructions: relevanceInstructions,
		Criteria:     map[string]string{"true": relevanceKeepCriterion, "false": relevanceDropCriterion},
	}
	for i, message := range messages {
		id := "match_" + strconv.Itoa(i)
		candidates = append(candidates, historyCandidate{
			ID: id, MessageText: message.MessageText, IsUserMessage: message.IsUserMessage, CreatedAt: message.CreatedAt,
		})
		questions[id] = question
	}
	response, err := provider.GetDecisionsCompletion(ctx, types.JevRequest{
		Model:     historyDecisionsModel,
		State:     map[string]any{"query": query, "searchText": searchText, "candidates": candidates},
		Questions: questions,
	})
	if err != nil {
		return nil, err
	}

	kept := make([]model.Message, 0, len(messages))
	for i, candidate := range candidates {
		answer := response.Answers[candidate.ID]
		score := answer.Noul
		if score == nil {
			score = answer.Value
		}
		if (answer.Type != "noul" && answer.Type != "") || score == nil || !(*score >= 0 && *score <= 1) {
			return nil, fmt.Errorf("missing or invalid relevance decision for %s", candidate.ID)
		}
		if *score > 0.5 {
			kept = append(kept, messages[i])
		}
	}
	return kept, nil
}
