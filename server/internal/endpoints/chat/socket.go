package chat

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/somtoJF/flightGIS/internal/agents/tools"
	"github.com/somtoJF/flightGIS/internal/endpoints/auth"
	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/gorm"
)

type transcript struct {
	Title    string          `json:"title"`
	Messages []model.Message `json:"messages"`
}

type socketEvent struct {
	Type    string         `json:"type"`
	History *transcript    `json:"history,omitempty"`
	Message *model.Message `json:"message,omitempty"`
	Error   string         `json:"error,omitempty"`
}

func (e *Endpoint) connect(c *gin.Context) {
	if c.GetHeader("Origin") != e.clientOrigin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Invalid chat origin"})
		return
	}
	chatID, err := uuid.Parse(c.Param("chatId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid chat ID"})
		return
	}
	ctx := c.Request.Context()
	userID := auth.CurrentUser(c).ID
	chat, err := findChat(e.db.WithContext(ctx), userID, chatID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Chat not found"})
		return
	}
	if err != nil {
		slog.ErrorContext(ctx, "look up chat", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not open the chat"})
		return
	}
	conn, err := websocket.Accept(c.Writer, c.Request, &websocket.AcceptOptions{
		OriginPatterns: []string{e.clientOrigin},
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(requestByteLimit)

	if !e.sendHistory(ctx, conn, chat) {
		return
	}
	for e.readTurn(ctx, conn, userID, chatID) {
	}
}

func (e *Endpoint) sendHistory(ctx context.Context, conn *websocket.Conn, chat model.Chat) bool {
	messages, err := tools.NewChatHistory(e.db, chat.ID).Transcript(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "load chat transcript", "error", err)
		_ = writeEvent(ctx, conn, socketEvent{Type: "error", Error: "Could not load chat history"})
		return false
	}
	return writeEvent(ctx, conn, socketEvent{
		Type: "history", History: &transcript{Title: chat.Title, Messages: messages},
	}) == nil
}

func (e *Endpoint) readTurn(ctx context.Context, conn *websocket.Conn, userID uint, chatID uuid.UUID) bool {
	messageType, data, err := conn.Read(ctx)
	if err != nil {
		return false
	}
	var request messageRequest
	if messageType != websocket.MessageText || json.Unmarshal(data, &request) != nil {
		return writeEvent(ctx, conn, socketEvent{Type: "error", Error: "Invalid message payload"}) == nil
	}
	message, ok := request.text()
	if !ok {
		return writeEvent(ctx, conn, socketEvent{Type: "error", Error: "Enter a message up to 8 KB"}) == nil
	}
	request.MessageText = message
	return e.sendReply(ctx, conn, userID, chatID, request)
}

func (e *Endpoint) sendReply(ctx context.Context, conn *websocket.Conn, userID uint, chatID uuid.UUID, request messageRequest) bool {
	turnCtx, cancel := context.WithTimeout(ctx, turnTimeout)
	defer cancel()
	messages, err := e.reply(turnCtx, userID, chatID, request)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		_ = writeEvent(ctx, conn, socketEvent{Type: "error", Error: "Chat not found"})
		return false
	}
	if errors.Is(err, errApproval) {
		return writeEvent(ctx, conn, socketEvent{Type: "error", Error: err.Error()}) == nil
	}
	if err != nil {
		slog.ErrorContext(turnCtx, "send chat reply", "error", err)
		return writeEvent(ctx, conn, socketEvent{Type: "error", Error: "Could not send the message. Try again."}) == nil
	}
	if err := writeEvent(ctx, conn, socketEvent{Type: "user_message", Message: &messages[0]}); err != nil {
		return false
	}
	return writeEvent(ctx, conn, socketEvent{Type: "assistant_message", Message: &messages[1]}) == nil
}

func writeEvent(ctx context.Context, conn *websocket.Conn, event socketEvent) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return wsjson.Write(ctx, conn, event)
}
