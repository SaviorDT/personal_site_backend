package routers

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	storageController "personal_site/controllers/storage"
	"personal_site/middlewares"
)

type storageRouter struct{}

func (s storageRouter) RegisterRoutes(r *gin.RouterGroup, db *gorm.DB) {
	r.Use(middlewares.AuthOptional())

	// folder
	r.POST("/folder/*folder_path", func(c *gin.Context) {
		storageController.CreateFolder(c)
	})
	r.GET("/folder/*folder_path", func(c *gin.Context) {
		storageController.ListFolder(c)
	})
	r.PATCH("/folder/*folder_path", func(c *gin.Context) {
		storageController.UpdateFolder(c)
	})
	r.DELETE("/folder/*folder_path", func(c *gin.Context) {
		storageController.DeleteFolder(c)
	})

	// file
	r.GET("/file/*file_path", func(c *gin.Context) {
		storageController.GetFile(c)
	})
	r.POST("/file/*file_path", func(c *gin.Context) {
		storageController.UploadFile(c)
	})
	r.PUT("/file/*file_path", func(c *gin.Context) {
		storageController.WriteChunk(c)
	})
	r.PATCH("/file/*file_path", func(c *gin.Context) {
		storageController.UpdateFile(c)
	})
	r.DELETE("/file/*file_path", func(c *gin.Context) {
		storageController.DeleteFile(c)
	})

	// share
	// Create a share code for a file or folder. Uses the same AuthOptional
	// scoping as the rest of storage (path is namespaced to the caller's own
	// userID, or the shared anonymous storage if logged out).
	r.GET("/share_code/*file_or_folder_path", func(c *gin.Context) {
		storageController.CreateShareCode(c, db)
	})
	// Consume a share code. These are intentionally left public (no auth
	// middleware beyond the group's AuthOptional, which they don't rely on)
	// since the whole point of a share link is to work without logging in.
	//
	// share_code is a single opaque token, so it's a named `:share_code`
	// param rather than a `*` catch-all — Gin only allows a catch-all as the
	// very last segment of a route, and share_folder's routes need the
	// trailing *file_path/*folder_path catch-all for the nested path.
	r.GET("/share_file/:share_code", func(c *gin.Context) {
		storageController.GetSharedFile(c, db)
	})
	r.GET("/share_folder/:share_code/file/*file_path", func(c *gin.Context) {
		storageController.GetSharedFolderFile(c, db)
	})
	r.GET("/share_folder/:share_code/folder/*folder_path", func(c *gin.Context) {
		storageController.GetSharedFolderFolder(c, db)
	})
}
