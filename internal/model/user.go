package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	UserStatusDisabled int16 = 0
	UserStatusActive   int16 = 1

	UserRoleUser  = "user"
	UserRoleAdmin = "admin"
	UserRoleGuest = "guest"
)

// User 对应 users 表。
type User struct {
	ID           string         `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Username     string         `gorm:"type:varchar(64);not null;index" json:"username"`
	PasswordHash string         `gorm:"type:varchar(64);not null" json:"-"`
	Salt         string         `gorm:"type:varchar(32);not null;default:''" json:"-"`
	Nickname     string         `gorm:"type:varchar(64);not null;default:''" json:"nickname"`
	Role         string         `gorm:"type:varchar(32);not null;default:'user';index" json:"role"`
	Status       int16          `gorm:"type:smallint;not null;default:1" json:"status"`
	CreatedAt    time.Time      `gorm:"not null" json:"created_at"`
	UpdatedAt    time.Time      `gorm:"not null" json:"updated_at"`
	DeletedAt    gorm.DeletedAt `gorm:"index" json:"-"`
}

func (User) TableName() string { return "users" }

func (u *User) BeforeCreate(_ *gorm.DB) error {
	if u.ID == "" {
		u.ID = uuid.NewString()
	}
	if u.Nickname == "" {
		u.Nickname = u.Username
	}
	if u.Role == "" {
		u.Role = UserRoleUser
	}
	return nil
}
