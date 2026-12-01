package chat

import (
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/somtoJF/flightGIS/internal/agents/tools"
	"github.com/somtoJF/flightGIS/internal/model"
)

var errApproval = errors.New("Location approval is no longer valid. Reconnect for the latest choices.")

type answerRequest struct {
	MessageID   uuid.UUID `json:"messageId"`
	ChoiceIndex *int      `json:"choiceIndex"`
}

func approvedMessage(chatID uint, request messageRequest, state tools.RouteState) (model.Message, error) {
	start, err := validateAnswer(request.StartAnswer, state.Start)
	if err != nil {
		return model.Message{}, fmt.Errorf("Start: %w", err)
	}
	end, err := validateAnswer(request.EndAnswer, state.End)
	if err != nil {
		return model.Message{}, fmt.Errorf("Destination: %w", err)
	}
	return model.Message{
		ChatID: chatID, IsUserMessage: true, MessageText: request.MessageText,
		StartAnswer: start, EndAnswer: end,
	}, nil
}

func validateAnswer(answer *answerRequest, endpoint tools.RouteEndpoint) (*model.LocationAnswer, error) {
	if answer == nil {
		return nil, nil
	}
	if answer.MessageID == uuid.Nil || answer.MessageID != endpoint.OfferID || answer.ChoiceIndex == nil ||
		*answer.ChoiceIndex < 0 || *answer.ChoiceIndex >= len(endpoint.Choices) {
		return nil, errApproval
	}
	index := *answer.ChoiceIndex
	return &model.LocationAnswer{MessageID: answer.MessageID, ChoiceIndex: index, Location: endpoint.Choices[index]}, nil
}
