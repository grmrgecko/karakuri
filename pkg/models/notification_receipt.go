package models

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	db "github.com/grmrgecko/karakuri/pkg/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// NotificationReceipt records a provider delivery without storing the message.
type NotificationReceipt struct {
	ConnectionID uuid.UUID `gorm:"type:char(36);primaryKey"`
	Digest       string    `gorm:"size:64;primaryKey"`
	ExpiresAt    time.Time `gorm:"not null;index"`
}

// ClaimNotificationReceipt reserves one start attempt for an accepted delivery.
func ClaimNotificationReceipt(ctx context.Context, connection uuid.UUID, digest string, now, expires time.Time) (bool, error) {
	var inserted bool
	err := db.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("expires_at <= ?", now).Delete(&NotificationReceipt{}).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&NotificationReceipt{}).Where("connection_id = ?", connection).Count(&count).Error; err != nil {
			return err
		}
		if count >= 10000 {
			return fmt.Errorf("notification receipt capacity reached")
		}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&NotificationReceipt{
			ConnectionID: connection, Digest: digest, ExpiresAt: expires,
		})
		inserted = result.RowsAffected == 1
		return result.Error
	})
	return inserted, err
}
