package chat

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	chatagent "github.com/somtoJF/flightGIS/internal/agents/chat"
	"github.com/somtoJF/flightGIS/internal/agents/tools"
	"github.com/somtoJF/flightGIS/internal/endpoints/auth"
	"github.com/somtoJF/flightGIS/internal/model"
	"gorm.io/gorm"
)

const (
	messageByteLimit = 8 << 10
	requestByteLimit = 64 << 10
	turnTimeout      = time.Minute
)

type agent interface {
	Start(context.Context, string) (chatagent.Turn, error)
	Reply(context.Context, string, tools.ChatHistory, tools.RouteState) (chatagent.Turn, error)
}

type Endpoint struct {
	db           *gorm.DB
	agent        agent
	clientOrigin string
}

func NewEndpoint(db *gorm.DB, agent agent, clientOrigin string) *Endpoint {
	return &Endpoint{db: db, agent: agent, clientOrigin: clientOrigin}
}

func (e *Endpoint) RegisterRoutes(router *gin.Engine, requireUser gin.HandlerFunc) {
	routes := router.Group("/chats", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
	}, requireUser)
	routes.POST("", e.create)
	routes.GET("", e.list)
	routes.PATCH("/:chatId/pin", e.setPinned)
	routes.GET("/:chatId/messages", e.connect)
}

type messageRequest struct {
	EndpointAnswers []answerRequest `json:"endpointAnswers"`
	MessageText     string          `json:"messageText"`
	StartAnswer     *answerRequest  `json:"startAnswer"`
	EndAnswer       *answerRequest  `json:"endAnswer"`
}

type chatCreation struct {
	ChatID      uuid.UUID           `json:"chatId"`
	Suggestions *messageSuggestions `json:"suggestions,omitempty"`
}

type messageSuggestions struct {
	MessageID uuid.UUID `json:"messageId"`
	Prompts   []string  `json:"prompts"`
}

func (r messageRequest) text() (string, bool) {
	text := strings.TrimSpace(r.MessageText)
	return text, text != "" && len(text) <= messageByteLimit
}

func (e *Endpoint) create(c *gin.Context) {
	var request messageRequest
	if c.ContentType() != "application/json" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Expected a JSON request"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, requestByteLimit)
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}
	if len(request.EndpointAnswers) > 0 || request.StartAnswer != nil || request.EndAnswer != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Approve locations in an existing chat"})
		return
	}
	message, ok := request.text()
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Enter a message up to 8 KB"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), turnTimeout)
	defer cancel()
	created, err := e.startChat(ctx, auth.CurrentUser(c).ID, message)
	if err != nil {
		slog.ErrorContext(ctx, "create chat", "error", err)
		status := http.StatusInternalServerError
		if errors.Is(err, context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
		} else if errors.Is(err, errAgent) {
			status = http.StatusBadGateway
		}
		c.JSON(status, gin.H{"error": "Could not start the chat. Try again."})
		return
	}
	c.JSON(http.StatusCreated, created)
}

func findChat(db *gorm.DB, userID uint, chatID uuid.UUID) (model.Chat, error) {
	var chat model.Chat
	err := db.Where("id_external = ? AND user_id = ?", chatID, userID).First(&chat).Error
	return chat, err
}
