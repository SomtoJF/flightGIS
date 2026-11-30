package chat

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	chatagent "github.com/somtoJF/flightGIS/internal/agents/chat"
	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errAgent = errors.New("chat agent failed")

func (e *Endpoint) startChat(ctx context.Context, userID uint, prompt string) (uuid.UUID, error) {
	chat := model.Chat{UserID: userID}
	err := e.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&chat).Error; err != nil {
			return err
		}
		if _, err := saveMessage(tx, chat.ID, true, prompt); err != nil {
			return err
		}
		turn, err := e.agent.Start(ctx, prompt)
		if err != nil {
			return fmt.Errorf("%w: %w", errAgent, err)
		}
		if err := tx.Model(&chat).Update("title", turn.Title).Error; err != nil {
			return err
		}
		_, err = saveMessage(tx, chat.ID, false, turn.Reply)
		return err
	})
	return chat.IdExternal, err
}

func (e *Endpoint) reply(ctx context.Context, userID uint, chatID uuid.UUID, prompt string) ([]model.Message, error) {
	var messages []model.Message
	err := e.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Hold the chat row lock through generation so each turn sees its predecessor.
		chat, err := findChat(tx.Clauses(clause.Locking{Strength: "UPDATE"}), userID, chatID)
		if err != nil {
			return err
		}
		turn, err := e.agent.Reply(ctx, prompt, chatagent.NewHistory(tx, chat.ID))
		if err != nil {
			return fmt.Errorf("%w: %w", errAgent, err)
		}
		messages = []model.Message{
			{ChatID: chat.ID, IsUserMessage: true, MessageText: prompt},
			{ChatID: chat.ID, MessageText: turn.Reply},
		}
		if err := tx.Create(&messages).Error; err != nil {
			return err
		}
		return tx.Model(&chat).Update("updated_at", time.Now()).Error
	})
	return messages, err
}

func saveMessage(tx *gorm.DB, chatID uint, isUser bool, text string) (model.Message, error) {
	message := model.Message{ChatID: chatID, IsUserMessage: isUser, MessageText: text}
	err := tx.Create(&message).Error
	return message, err
}
