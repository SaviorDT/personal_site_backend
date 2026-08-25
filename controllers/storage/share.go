package storage

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	path := c.Param("file_or_folder_path")

	fullPath, err := convertToStoragePath(path, c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid path"})
		return
	}

	info, err := os.Stat(fullPath)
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
		Path:      strings.TrimPrefix(path, "/"),
		Type:      shareType,
		ExpiresAt: time.Now().Add(expiresIn),
	}

	if err := db.Create(&share).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create share code"})
		return
	}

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
func loadValidShare(db *gorm.DB, code string, expectedType models.ShareType) (*models.ShareCode, int, string) {
	var share models.ShareCode
	if err := db.Where("code = ?", code).First(&share).Error; err != nil {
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

	_ = db.Model(&share).UpdateColumn("use_count", gorm.Expr("use_count + 1")).Error

	return &share, 0, ""
}

func shareOwnerID(share *models.ShareCode) uint {
	if share.OwnerID == nil {
		return 0
	}
	return *share.OwnerID
}

// sharedRootPath resolves the on-disk path that a share code's Path points
// at, i.e. the virtual "root" that share_folder's *file_path/*folder_path
// are resolved against.
func sharedRootPath(share *models.ShareCode) (string, error) {
	return getFilePath(shareOwnerID(share), share.Path, NormalFile)
}

// isWithinRoot reports whether target is root itself or lexically nested
// inside it, blocking a *file_path/*folder_path containing ".." from
// escaping the folder that was actually shared.
func isWithinRoot(root, target string) bool {
	root = filepath.Clean(root)
	target = filepath.Clean(target)
	if target == root {
		return true
	}
	return strings.HasPrefix(target, root+string(os.PathSeparator))
}

// GetSharedFile serves the file a "file" share code points at. Public, no
// authentication required.
func GetSharedFile(c *gin.Context, db *gorm.DB) {
	code := c.Param("share_code")

	share, status, errMsg := loadValidShare(db, code, models.ShareTypeFile)
	if share == nil {
		c.JSON(status, gin.H{"error": errMsg})
		return
	}

	if DefaultStorageManager.HasActiveSession(shareOwnerID(share), share.Path) {
		c.JSON(http.StatusLocked, gin.H{"error": "File has an upload in progress"})
		return
	}

	fullPath, err := sharedRootPath(share)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to resolve shared file"})
		return
	}

	c.File(fullPath)
}

// GetSharedFolderFile serves a file nested inside a "folder" share code,
// with the share's Path acting as the root that *file_path is resolved
// against. Public, no authentication required.
func GetSharedFolderFile(c *gin.Context, db *gorm.DB) {
	code := c.Param("share_code")
	subPath := c.Param("file_path")

	share, status, errMsg := loadValidShare(db, code, models.ShareTypeFolder)
	if share == nil {
		c.JSON(status, gin.H{"error": errMsg})
		return
	}

	root, err := sharedRootPath(share)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to resolve shared folder"})
		return
	}

	fullPath := filepath.Join(root, subPath)
	if !isWithinRoot(root, fullPath) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid file path"})
		return
	}

	relPath := filepath.Join(share.Path, subPath)
	if DefaultStorageManager.HasActiveSession(shareOwnerID(share), relPath) {
		c.JSON(http.StatusLocked, gin.H{"error": "File has an upload in progress"})
		return
	}

	c.File(fullPath)
}

// GetSharedFolderFolder lists the contents of a folder nested inside a
// "folder" share code, with the share's Path acting as the root that
// *folder_path is resolved against. Public, no authentication required.
func GetSharedFolderFolder(c *gin.Context, db *gorm.DB) {
	code := c.Param("share_code")
	subPath := c.Param("folder_path")

	share, status, errMsg := loadValidShare(db, code, models.ShareTypeFolder)
	if share == nil {
		c.JSON(status, gin.H{"error": errMsg})
		return
	}

	root, err := sharedRootPath(share)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to resolve shared folder"})
		return
	}

	fullPath := filepath.Join(root, subPath)
	if !isWithinRoot(root, fullPath) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid folder path"})
		return
	}

	folderContent, err := getFolderContent(fullPath)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{})
		return
	}

	c.JSON(http.StatusOK, folderContent)
}
