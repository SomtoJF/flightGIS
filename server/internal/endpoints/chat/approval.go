package chat

import (
	"errors"

	"github.com/google/uuid"
	"github.com/somtoJF/flightGIS/internal/agents/tools"
	"github.com/somtoJF/flightGIS/internal/model"
)

var errApproval = errors.New("Location approval is no longer valid. Reconnect for the latest choices.")

type answerRequest struct {
	SlotID      string    `json:"slotId"`
	MessageID   uuid.UUID `json:"messageId"`
	ChoiceIndex *int      `json:"choiceIndex"`
}

func approvedMessage(chatID uint, request messageRequest, state tools.RouteState) (model.Message, error) {
	message := model.Message{ChatID: chatID, IsUserMessage: true, MessageText: request.MessageText}
	answers := request.EndpointAnswers
	// Legacy clients can approve original offers using the former start/end fields.
	if request.StartAnswer != nil || request.EndAnswer != nil {
		if len(answers) > 0 {
			return model.Message{}, errApproval
		}
		if request.StartAnswer != nil {
			answer := *request.StartAnswer
			answer.SlotID = "start"
			answers = append(answers, answer)
		}
		if request.EndAnswer != nil {
			answer := *request.EndAnswer
			answer.SlotID = "destination"
			answers = append(answers, answer)
		}
	}
	seen := make(map[string]bool, len(answers))
	for _, answer := range answers {
		endpoint := state.Endpoint(answer.SlotID)
		if seen[answer.SlotID] || !validAnswer(answer, endpoint) {
			return model.Message{}, errApproval
		}
		seen[answer.SlotID] = true
		index := *answer.ChoiceIndex
		message.EndpointAnswers = append(message.EndpointAnswers, model.LocationAnswer{
			SlotID: answer.SlotID, MessageID: answer.MessageID, ChoiceIndex: index, Location: endpoint.Choices[index],
		})
	}
	return message, nil
}

func validAnswer(answer answerRequest, endpoint *tools.RouteEndpoint) bool {
	return endpoint != nil && answer.MessageID != uuid.Nil && answer.MessageID == endpoint.OfferID &&
		answer.ChoiceIndex != nil && *answer.ChoiceIndex >= 0 && *answer.ChoiceIndex < len(endpoint.Choices)
}
