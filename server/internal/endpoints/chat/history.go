package chat

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/somtoJF/flightGIS/internal/endpoints/auth"
	"github.com/somtoJF/flightGIS/internal/model"
)

type chatSummary struct {
	ExternalID uuid.UUID `json:"externalId"`
	Title      string    `json:"title"`
	CreatedAt  time.Time `json:"createdAt"`
}

type chatList struct {
	Pinned   []chatSummary `json:"pinned"`
	Unpinned []chatSummary `json:"unpinned"`
}

func (e *Endpoint) list(c *gin.Context) {
	ctx := c.Request.Context()
	var chats []model.Chat
	err := e.db.WithContext(ctx).
		Select("id_external", "title", "created_at", "pinned").
		Where("user_id = ?", auth.CurrentUser(c).ID).
		Order("created_at DESC, id DESC").
		Find(&chats).Error
	if err != nil {
		slog.ErrorContext(ctx, "list chats", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not load chat history"})
		return
	}

	result := chatList{Pinned: []chatSummary{}, Unpinned: []chatSummary{}}
	for _, chat := range chats {
		item := chatSummary{ExternalID: chat.IdExternal, Title: chat.Title, CreatedAt: chat.CreatedAt}
		if chat.Pinned {
			result.Pinned = append(result.Pinned, item)
		} else {
			result.Unpinned = append(result.Unpinned, item)
		}
	}
	c.JSON(http.StatusOK, result)
}

func (e *Endpoint) setPinned(c *gin.Context) {
	id, err := uuid.Parse(c.Param("chatId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid chat ID"})
		return
	}

	var request struct {
		Pinned *bool `json:"pinned"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, requestByteLimit)
	if c.ContentType() != "application/json" || c.ShouldBindJSON(&request) != nil || request.Pinned == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Expected a JSON boolean in pinned"})
		return
	}

	ctx := c.Request.Context()
	result := e.db.WithContext(ctx).Model(&model.Chat{}).
		Where("id_external = ? AND user_id = ?", id, auth.CurrentUser(c).ID).
		Update("pinned", *request.Pinned)
	if result.Error != nil {
		slog.ErrorContext(ctx, "set chat pin", "error", result.Error)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not update the chat pin"})
		return
	}
	if result.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Chat not found"})
		return
	}
	c.Status(http.StatusNoContent)
}
