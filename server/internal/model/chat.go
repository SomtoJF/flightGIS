package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Chat struct {
	ID         uint           `gorm:"primaryKey;autoIncrement" json:"-"`
	IdExternal uuid.UUID      `gorm:"type:uuid;not null;unique;default:gen_random_uuid()" json:"id"`
	UserID     uint           `gorm:"not null;index" json:"-"`
	User       User           `gorm:"foreignKey:UserID;constraint:OnDelete:RESTRICT" json:"-"`
	Title      string         `gorm:"not null" json:"title"`
	Pinned     bool           `gorm:"not null;default:false" json:"pinned"`
	CreatedAt  time.Time      `json:"createdAt"`
	UpdatedAt  time.Time      `json:"updatedAt"`
	DeletedAt  gorm.DeletedAt `json:"-"`
}

type Message struct {
	ID            uint      `gorm:"primaryKey;autoIncrement" json:"-"`
	IdExternal    uuid.UUID `gorm:"type:uuid;not null;unique;default:gen_random_uuid()" json:"id"`
	ChatID        uint      `gorm:"not null;index" json:"-"`
	Chat          Chat      `gorm:"foreignKey:ChatID;constraint:OnDelete:CASCADE" json:"-"`
	IsUserMessage bool      `gorm:"not null" json:"isUserMessage"`
	// The idx_messages_text_search index covers to_tsvector('english', message_text).
	MessageText string         `gorm:"not null" json:"messageText"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"-"`
	DeletedAt   gorm.DeletedAt `json:"-"`
}
