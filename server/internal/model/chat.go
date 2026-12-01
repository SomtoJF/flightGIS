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
