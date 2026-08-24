package tasks

import (
	"log"
	"time"

	"personal_site/controllers/storage"
)

// ClearExpiredUploads 每小時清理一次超過一小時沒有寫入的上傳 session。
func ClearExpiredUploads() {
	go func() {
		for {
			purged := storage.DefaultStorageManager.PurgeExpiredUploads(time.Hour)
			for _, key := range purged {
				log.Println("[ClearExpiredUploads] purged expired upload session:", key)
			}
			time.Sleep(time.Hour)
		}
	}()
}
