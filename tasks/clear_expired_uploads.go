package tasks

import (
	"time"

	"personal_site/controllers/storage"
)

// ClearExpiredUploads 每小時清理一次超過一小時沒有寫入的上傳 session。
func ClearExpiredUploads() {
	go func() {
		for {
			storage.DefaultStorageManager.PurgeExpiredUploads(time.Hour)
			time.Sleep(time.Hour)
		}
	}()
}
