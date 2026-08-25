package models

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

// ShareType identifies what a ShareCode points at.
type ShareType string

const (
	ShareTypeFile   ShareType = "file"
	ShareTypeFolder ShareType = "folder"
)

func (s ShareType) IsValid() bool {
	switch s {
	case ShareTypeFile, ShareTypeFolder:
		return true
	default:
		return false
	}
}

// ShareCode represents a public, unauthenticated link into a user's storage.
// It points at a single Path (a file or a folder, per Type) and is looked up
// by Code from the storage/share_* endpoints, without requiring login.
//
// OwnerID is nullable: storage shared by users who are not logged in has no
// real owning row in the users table (they're all scoped under the
// synthetic anonymous userID 0), so it stays NULL for those shares.
//
// ExpiresAt is enforced: requests against an expired share are rejected.
// UseCount is purely informational and is never enforced as a limit.
// Disabled is unused for now (nothing ever sets it to true) — it's reserved
// for a future "revoke a share" feature; consuming endpoints already check
// it so that feature won't need any changes on the read path.
type ShareCode struct {
	gorm.Model `gorm:"embedded"`
	Code       string    `gorm:"size:32;not null;uniqueIndex" json:"code"`
	OwnerID    *uint     `gorm:"index" json:"owner_id"`
	Owner      *User     `gorm:"foreignKey:OwnerID" json:"-"`
	Path       string    `gorm:"size:2048;not null" json:"path"`
	Type       ShareType `gorm:"size:16;not null" json:"type"`
	ExpiresAt  time.Time `gorm:"not null" json:"expires_at"`
	UseCount   uint      `gorm:"not null;default:0" json:"use_count"`
	Disabled   bool      `gorm:"not null;default:false" json:"disabled"`
}

func (ShareCode) TableName() string {
	return "share_codes"
}

// BeforeSave validates Type on every Create/Save. Note this also fires for
// db.Model(&ShareCode{}).Update(...) against a zero-value struct, which will
// fail validation since Type is empty on that struct — use UpdateColumn (as
// the use_count and, eventually, disabled updates do) to flip a single
// column without going through this hook.
func (s *ShareCode) BeforeSave(tx *gorm.DB) (err error) {
	if !s.Type.IsValid() {
		return fmt.Errorf("invalid share type: %s", s.Type)
	}
	return nil
}
