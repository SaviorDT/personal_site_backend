package storage

import (
	"errors"
	"log/slog"
	"strconv"

	"github.com/gin-gonic/gin"

	"personal_site/controllers/utils"
	"personal_site/logging"
)

type initUploadRequest struct {
	Size uint64 `json:"size"`
}

type updateFileRequest struct {
	Path string `json:"path"`
}

func GetFile(c *gin.Context) {
	filePath := c.Param("file_path")
	userID := utils.GetUserID(c)

	rel, err := normalizePath(filePath)
	if err != nil {
		c.JSON(400, gin.H{"error": "Invalid path"})
		return
	}
	if DefaultStorageManager.HasActiveSession(userID, rel) {
		c.JSON(423, gin.H{"error": "File has an upload in progress"})
		return
	}
	space, err := openCallerSpace(c)
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "get file: open storage space failed", "error", err)
		c.JSON(500, gin.H{"error": "Cannot get file"})
		return
	}
	defer space.Close()

	serveFile(c, space, rel)
}

func DeleteFile(c *gin.Context) {
	filePath := c.Param("file_path")
	userID := utils.GetUserID(c)

	if sessionID := c.Query("session_id"); sessionID != "" {
		if err := DefaultStorageManager.CancelUpload(userID, filePath, sessionID); err != nil {
			writeSessionError(c, err, "Failed to cancel upload")
			return
		}
		slog.InfoContext(c.Request.Context(), "upload cancelled", "event", "storage.upload_cancelled")
		c.JSON(200, gin.H{"message": "Upload cancelled successfully"})
		return
	}

	rel, err := normalizeEntryPath(filePath)
	if err != nil {
		c.JSON(400, gin.H{"error": "Invalid path"})
		return
	}
	if DefaultStorageManager.HasActiveSession(userID, rel) {
		c.JSON(423, gin.H{"error": "File has an upload in progress"})
		return
	}
	space, err := openCallerSpace(c)
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "delete file: open storage space failed", "error", err)
		c.JSON(500, gin.H{"error": "Failed to delete file"})
		return
	}
	defer space.Close()

	if err := space.Remove(rel); err != nil {
		slog.ErrorContext(c.Request.Context(), "delete file: remove failed", "error", err)
		c.JSON(500, gin.H{"error": "Failed to delete file"})
		return
	}

	slog.InfoContext(c.Request.Context(), "file deleted", "event", "storage.file_deleted")
	c.JSON(200, gin.H{"message": "File deleted successfully"})
}

// UploadFile starts a resumable upload session and returns a session_id.
func UploadFile(c *gin.Context) {
	var req initUploadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "Invalid request payload"})
		return
	}

	filePath := c.Param("file_path")
	userID := utils.GetUserID(c)

	sessionID, err := DefaultStorageManager.CreateFile(userID, filePath, req.Size)
	if err != nil {
		writeSessionError(c, err, "Failed to create upload session")
		return
	}

	slog.InfoContext(c.Request.Context(), "upload started", "event", "storage.upload_started", "size", req.Size)
	c.JSON(201, gin.H{"session_id": sessionID})
}

// WriteChunk writes one segment (raw body, at query params session_id+offset)
// of an in-progress upload. Segments may arrive in any order, and in
// parallel, as long as they don't overlap.
func WriteChunk(c *gin.Context) {
	filePath := c.Param("file_path")
	userID := utils.GetUserID(c)

	sessionID := c.Query("session_id")
	if sessionID == "" {
		c.JSON(400, gin.H{"error": "Missing session_id"})
		return
	}

	offset, err := strconv.ParseUint(c.Query("offset"), 10, 64)
	if err != nil {
		c.JSON(400, gin.H{"error": "Invalid or missing offset"})
		return
	}

	// The range is reserved before the body is read, so its length must be known.
	length := c.Request.ContentLength
	if length < 0 {
		c.JSON(411, gin.H{"error": "Content-Length is required"})
		return
	}

	completed, err := DefaultStorageManager.WriteFile(userID, filePath, sessionID, offset, uint64(length), c.Request.Body)
	if err != nil {
		writeSessionError(c, err, "Failed to write chunk")
		return
	}

	if completed {
		slog.InfoContext(c.Request.Context(), "upload completed", "event", "storage.upload_completed")
		c.JSON(200, gin.H{"status": "completed"})
	} else {
		logging.MarkRoutine(c.Request.Context())
		c.JSON(200, gin.H{"status": "in_progress"})
	}
}

func UpdateFile(c *gin.Context) {
	filePath := c.Param("file_path")
	userID := utils.GetUserID(c)

	rel, err := normalizePath(filePath)
	if err != nil {
		c.JSON(400, gin.H{"error": "Invalid path"})
		return
	}
	if DefaultStorageManager.HasActiveSession(userID, rel) {
		c.JSON(423, gin.H{"error": "File has an upload in progress"})
		return
	}
	space, err := openCallerSpace(c)
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "move file: open storage space failed", "error", err)
		c.JSON(500, gin.H{"error": "Failed to update file"})
		return
	}
	defer space.Close()

	updateReq := updateFileRequest{}
	if err := c.ShouldBindJSON(&updateReq); err != nil {
		c.JSON(400, gin.H{"error": "Invalid request payload"})
		return
	}

	newFilePath := updateReq.Path
	if newFilePath != "" {
		newRel, err := normalizeEntryPath(newFilePath)
		if err != nil || rel == spaceRootPath {
			c.JSON(400, gin.H{"error": "Invalid new file path"})
			return
		}
		if DefaultStorageManager.HasActiveSession(userID, newRel) {
			c.JSON(423, gin.H{"error": "Destination file has an upload in progress"})
			return
		}
		if err := move(space, rel, newRel); err != nil {
			slog.ErrorContext(c.Request.Context(), "move file: rename failed", "error", err)
			c.JSON(500, gin.H{"error": "Failed to move file"})
			return
		}
		slog.InfoContext(c.Request.Context(), "file moved", "event", "storage.file_moved")
	}

	c.JSON(200, gin.H{"message": "File updated successfully"})
}

func writeSessionError(c *gin.Context, err error, fallbackMessage string) {
	switch {
	case errors.Is(err, errInvalidPath):
		c.JSON(400, gin.H{"error": "Invalid path"})
	case errors.Is(err, ErrInvalidSize):
		c.JSON(400, gin.H{"error": "Invalid size"})
	case errors.Is(err, ErrOutOfRange):
		c.JSON(400, gin.H{"error": "Write exceeds the declared file size"})
	case errors.Is(err, ErrInvalidSession):
		c.JSON(403, gin.H{"error": "Invalid or expired session_id"})
	case errors.Is(err, ErrSessionNotFound):
		c.JSON(404, gin.H{"error": "Upload session not found"})
	case errors.Is(err, ErrOverlappingWrite):
		c.JSON(409, gin.H{"error": "Write overlaps with already written data"})
	default:
		slog.ErrorContext(c.Request.Context(), "upload: "+fallbackMessage, "error", err)
		c.JSON(500, gin.H{"error": fallbackMessage})
	}
}
