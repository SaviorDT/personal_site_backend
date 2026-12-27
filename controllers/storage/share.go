package storage

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"path"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"personal_site/controllers/utils"
	"personal_site/models"
)

const (
	shareCodeAlphabet     = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	shareCodeLength       = 16
	shareCodeGenRetries   = 5
	defaultShareExpiresIn = 7 * 24 * time.Hour
	maxShareExpiresIn     = 365 * 24 * time.Hour
)

// CreateShareCode creates a public, unauthenticated share link pointing at a
// file or folder under the caller's own storage (or the shared anonymous
// storage, for logged-out callers — same scoping rule as every other storage
// endpoint). Whether it's a file or a folder share is auto-detected from
// disk, never taken from the caller.
func CreateShareCode(c *gin.Context, db *gorm.DB) {
	sharePath, err := normalizePath(c.Param("file_or_folder_path"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid path"})
		return
	}
	space, err := openCallerSpace(c)
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "create share code: open storage space failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create share code"})
		return
	}
	defer space.Close()

	info, err := space.Stat(sharePath)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Path not found"})
		return
	}

	shareType := models.ShareTypeFile
	if info.IsDir() {
		shareType = models.ShareTypeFolder
	}

	expiresIn, expiresErrMsg := parseShareExpiresIn(c.Query("expires_in"))
	if expiresErrMsg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": expiresErrMsg})
		return
	}

	code, err := generateShareCode(db)
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "create share code: generate code failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate share code"})
		return
	}

	userID := utils.GetUserID(c)
	var ownerID *uint
	if userID != 0 {
		ownerID = &userID
	}

	share := models.ShareCode{
		Code:      code,
		OwnerID:   ownerID,
		Path:      sharePath,
		Type:      shareType,
		ExpiresAt: time.Now().Add(expiresIn),
	}

	if err := db.Create(&share).Error; err != nil {
		slog.ErrorContext(c.Request.Context(), "create share code: insert failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create share code"})
		return
	}

	slog.InfoContext(c.Request.Context(), "share code created", "event", "storage.share_created", "share_id", share.ID, "share_type", share.Type)
	c.JSON(http.StatusCreated, gin.H{"data": share})
}

// parseShareExpiresIn parses the optional expires_in query param (seconds).
// An empty string means "use the default". Anything else must be a positive
// integer no greater than maxShareExpiresIn, or it's rejected outright
// rather than silently clamped.
func parseShareExpiresIn(raw string) (time.Duration, string) {
	if raw == "" {
		return defaultShareExpiresIn, ""
	}

	seconds, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || seconds <= 0 {
		return 0, "Invalid expires_in: must be a positive integer number of seconds"
	}

	expiresIn := time.Duration(seconds) * time.Second
	if expiresIn > maxShareExpiresIn {
		return 0, fmt.Sprintf("Invalid expires_in: must not exceed %d seconds (1 year)", int64(maxShareExpiresIn.Seconds()))
	}

	return expiresIn, ""
}

// generateShareCode returns a random, unguessable base62 code. The code
// space (62^16) is large enough that a collision is effectively impossible,
// but existence is still checked before handing it back.
func generateShareCode(db *gorm.DB) (string, error) {
	for i := 0; i < shareCodeGenRetries; i++ {
		code, err := randomBase62(shareCodeLength)
		if err != nil {
			return "", err
		}

		var existing models.ShareCode
		err = db.Where("code = ?", code).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return code, nil
		}
		if err != nil {
			return "", err
		}
		// Collision — astronomically unlikely, but retry with a fresh code.
	}
	return "", errors.New("failed to generate a unique share code")
}

func randomBase62(length int) (string, error) {
	b := make([]byte, length)
	alphabetSize := big.NewInt(int64(len(shareCodeAlphabet)))
	for i := range b {
		n, err := rand.Int(rand.Reader, alphabetSize)
		if err != nil {
			return "", err
		}
		b[i] = shareCodeAlphabet[n.Int64()]
	}
	return string(b), nil
}

// loadValidShare looks up a share code and checks it exists, isn't disabled,
// hasn't expired, and matches the expected type. On success it bumps the
// (purely informational, never-enforced) use counter and returns the
// record; on failure it returns the HTTP status and message to send back.
func loadValidShare(ctx context.Context, db *gorm.DB, code string, expectedType models.ShareType) (*models.ShareCode, int, string) {
	var share models.ShareCode
	if err := db.Where("code = ?", code).First(&share).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			slog.ErrorContext(ctx, "open share: load share code failed", "error", err)
		}
		return nil, http.StatusNotFound, "Share code not found"
	}

	if share.Disabled {
		return nil, http.StatusForbidden, "Share code is disabled"
	}

	if time.Now().After(share.ExpiresAt) {
		return nil, http.StatusGone, "Share code has expired"
	}

	if share.Type != expectedType {
		return nil, http.StatusBadRequest, fmt.Sprintf("Share code type mismatch: expected %s, got %s", expectedType, share.Type)
	}

	if err := db.Model(&share).UpdateColumn("use_count", gorm.Expr("use_count + 1")).Error; err != nil {
		slog.WarnContext(ctx, "open share: update use count failed", "error", err, "share_id", share.ID)
	}

	return &share, 0, ""
}

func shareOwnerID(share *models.ShareCode) uint {
	if share.OwnerID == nil {
		return 0
	}
	return *share.OwnerID
}

// The stored path is checked again: records outlive the code that wrote them.
func openShareOwnerSpace(c *gin.Context, share *models.ShareCode) (*os.Root, string, bool) {
	sharePath, err := normalizePath(share.Path)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid path"})
		return nil, "", false
	}
	space, err := openSpace(shareOwnerID(share), NormalFile)
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "open share: open storage space failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to resolve share"})
		return nil, "", false
	}
	return space, sharePath, true
}

// GetSharedFile serves the file a "file" share code points at. Public, no
// authentication required.
func GetSharedFile(c *gin.Context, db *gorm.DB) {
	code := c.Param("share_code")

	share, status, errMsg := loadValidShare(c.Request.Context(), db, code, models.ShareTypeFile)
	if share == nil {
		c.JSON(status, gin.H{"error": errMsg})
		return
	}

	space, sharePath, ok := openShareOwnerSpace(c, share)
	if !ok {
		return
	}
	defer space.Close()

	if DefaultStorageManager.HasActiveSession(shareOwnerID(share), sharePath) {
		c.JSON(http.StatusLocked, gin.H{"error": "File has an upload in progress"})
		return
	}

	serveFile(c, space, sharePath)
}

// GetSharedFolderFile serves a file nested inside a "folder" share code.
// Public, no authentication required.
func GetSharedFolderFile(c *gin.Context, db *gorm.DB) {
	code := c.Param("share_code")

	share, status, errMsg := loadValidShare(c.Request.Context(), db, code, models.ShareTypeFolder)
	if share == nil {
		c.JSON(status, gin.H{"error": errMsg})
		return
	}

	subPath, err := normalizePath(c.Param("file_path"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid file path"})
		return
	}

	space, sharePath, ok := openShareOwnerSpace(c, share)
	if !ok {
		return
	}
	defer space.Close()

	if DefaultStorageManager.HasActiveSession(shareOwnerID(share), path.Join(sharePath, subPath)) {
		c.JSON(http.StatusLocked, gin.H{"error": "File has an upload in progress"})
		return
	}

	folder, err := space.OpenRoot(sharePath)
	if err != nil {
		logUnlessNotExist(c, "open share: open folder failed", err)
		http.NotFound(c.Writer, c.Request)
		return
	}
	defer folder.Close()

	serveFile(c, folder, subPath)
}

// GetSharedFolderFolder lists a folder nested inside a "folder" share code.
// Public, no authentication required.
func GetSharedFolderFolder(c *gin.Context, db *gorm.DB) {
	code := c.Param("share_code")

	share, status, errMsg := loadValidShare(c.Request.Context(), db, code, models.ShareTypeFolder)
	if share == nil {
		c.JSON(status, gin.H{"error": errMsg})
		return
	}

	subPath, err := normalizePath(c.Param("folder_path"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid folder path"})
		return
	}

	space, sharePath, ok := openShareOwnerSpace(c, share)
	if !ok {
		return
	}
	defer space.Close()

	folder, err := space.OpenRoot(sharePath)
	if err != nil {
		logUnlessNotExist(c, "list shared folder: read failed", err)
		c.JSON(http.StatusOK, gin.H{})
		return
	}
	defer folder.Close()

	folderContent, err := getFolderContent(folder, subPath)
	if err != nil {
		logUnlessNotExist(c, "list shared folder: read failed", err)
		c.JSON(http.StatusOK, gin.H{})
		return
	}

	c.JSON(http.StatusOK, folderContent)
}
