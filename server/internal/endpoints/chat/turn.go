package chat

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	chatagent "github.com/somtoJF/flightGIS/internal/agents/chat"
	"github.com/somtoJF/flightGIS/internal/agents/tools"
	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errAgent = errors.New("chat agent failed")

func (e *Endpoint) startChat(ctx context.Context, userID uint, prompt string) (chatCreation, error) {
	chat := model.Chat{UserID: userID}
	var assistant model.Message
	err := e.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&chat).Error; err != nil {
			return err
		}
		if err := tx.Create(&model.Message{ChatID: chat.ID, IsUserMessage: true, MessageText: prompt}).Error; err != nil {
			return err
		}
		turn, err := e.agent.Start(ctx, prompt)
		if err != nil {
			return fmt.Errorf("%w: %w", errAgent, err)
		}
		if err := tx.Model(&chat).Update("title", turn.Title).Error; err != nil {
			return err
		}
		assistant = assistantMessage(chat.ID, turn)
		return tx.Create(&assistant).Error
	})
	if err != nil {
		return chatCreation{}, err
	}
	created := chatCreation{ChatID: chat.IdExternal}
	if len(assistant.Suggestions) > 0 {
		created.Suggestions = &messageSuggestions{MessageID: assistant.IdExternal, Prompts: assistant.Suggestions}
	}
	return created, nil
}

func (e *Endpoint) reply(ctx context.Context, userID uint, chatID uuid.UUID, request messageRequest) ([]model.Message, error) {
	var messages []model.Message
	err := e.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Hold the chat row lock through generation so each turn sees its predecessor.
		chat, err := findChat(tx.Clauses(clause.Locking{Strength: "UPDATE"}), userID, chatID)
		if err != nil {
			return err
		}
		history := tools.NewChatHistory(tx, chat.ID)
		state, err := history.RouteState(ctx)
		if err != nil {
			return err
		}
		userMessage, err := approvedMessage(chat.ID, request, state)
		if err != nil {
			return err
		}
		state.Apply(userMessage)
		turn, err := e.agent.Reply(ctx, request.MessageText, history, state)
		if err != nil {
			return fmt.Errorf("%w: %w", errAgent, err)
		}
		messages = []model.Message{userMessage, assistantMessage(chat.ID, turn)}
		if err := tx.Create(&messages).Error; err != nil {
			return err
		}
		return tx.Model(&chat).Update("updated_at", time.Now()).Error
	})
	return messages, err
}

func assistantMessage(chatID uint, turn chatagent.Turn) model.Message {
	reply := turn.Reply
	if turn.FlightRoute != nil {
		reply = "**" + tripVerdict(turn.FlightRoute) + "**\n\n" + reply
	}
	return model.Message{
		ChatID: chatID, MessageText: reply, Suggestions: turn.Suggestions,
		EndpointChoices: turn.EndpointChoices,
		FlightRoute:     turn.FlightRoute, RouteMetadata: turn.Metadata,
		Zones: turn.Zones,
	}
}
