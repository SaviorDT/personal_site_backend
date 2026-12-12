package storage

import (
	"github.com/gin-gonic/gin"
)

type updateFolderRequest struct {
	Path string `json:"path"`
}

func CreateFolder(c *gin.Context) {
	folderPath, err := normalizePath(c.Param("folder_path"))
	if err != nil {
		c.JSON(400, gin.H{"error": "Invalid path"})
		return
	}
	space, err := openCallerSpace(c)
	if err != nil {
		c.JSON(500, gin.H{"error": "Failed to create directory"})
		return
	}
	defer space.Close()

	if err := mkDirIfNotExists(space, folderPath); err != nil {
		c.JSON(500, gin.H{"error": "Failed to create directory"})
		return
	}

	c.JSON(200, gin.H{"message": "Directory created successfully"})
}

func ListFolder(c *gin.Context) {
	folderPath, err := normalizePath(c.Param("folder_path"))
	if err != nil {
		c.JSON(400, gin.H{"error": "Invalid path"})
		return
	}
	space, err := openCallerSpace(c)
	if err != nil {
		c.JSON(500, gin.H{"error": "Failed to list folder contents"})
		return
	}
	defer space.Close()

	folderContent, err := getFolderContent(space, folderPath)
	if err != nil {
		c.JSON(200, gin.H{})
		return
	}

	c.JSON(200, folderContent)
}

func UpdateFolder(c *gin.Context) {
	folderPath, err := normalizePath(c.Param("folder_path"))
	if err != nil {
		c.JSON(400, gin.H{"error": "Invalid path"})
		return
	}
	space, err := openCallerSpace(c)
	if err != nil {
		c.JSON(500, gin.H{"error": "Failed to update folder"})
		return
	}
	defer space.Close()

	updateReq := updateFolderRequest{}
	if err := c.ShouldBindJSON(&updateReq); err != nil {
		c.JSON(400, gin.H{"error": "Invalid request payload"})
		return
	}

	if updateReq.Path != "" {
		newFolderPath, err := normalizeEntryPath(updateReq.Path)
		if err != nil || folderPath == spaceRootPath {
			c.JSON(400, gin.H{"error": "Invalid new folder path"})
			return
		}
		if err := move(space, folderPath, newFolderPath); err != nil {
			c.JSON(500, gin.H{"error": "Failed to move folder"})
			return
		}
	}

	c.JSON(200, gin.H{"message": "Folder updated successfully"})
}

func DeleteFolder(c *gin.Context) {
	folderPath, err := normalizeEntryPath(c.Param("folder_path"))
	if err != nil {
		c.JSON(400, gin.H{"error": "Invalid path"})
		return
	}
	space, err := openCallerSpace(c)
	if err != nil {
		c.JSON(500, gin.H{"error": "Failed to delete folder"})
		return
	}
	defer space.Close()

	if err := space.RemoveAll(folderPath); err != nil {
		c.JSON(500, gin.H{"error": "Failed to delete folder"})
		return
	}

	c.JSON(200, gin.H{"message": "Folder deleted successfully"})
}
