package storage

import (
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"personal_site/controllers/utils"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
)

var errDestinationExists = errors.New("destination already exists")

func mkDirIfNotExists(root *os.Root, folderPath string) error {
	if _, err := root.Stat(folderPath); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return root.MkdirAll(folderPath, os.ModePerm)
}

func getFolderContent(root *os.Root, folderPath string) ([]map[string]any, error) {
	folderContent := make([]map[string]any, 0)

	dir, err := root.Open(folderPath)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	contents, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(contents, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })

	for _, entry := range contents {
		entryPath := path.Join(folderPath, entry.Name())

		var size int64
		if entryInfo, err := root.Lstat(entryPath); err == nil {
			size = entryInfo.Size()
		}

		var mimeType string
		if entry.IsDir() {
			mimeType = "inode/directory"
		} else {
			mimeType = mime.TypeByExtension(filepath.Ext(entry.Name()))
			if mimeType == "" {
				f, err := root.Open(entryPath)
				if err == nil {
					buf := make([]byte, 512)
					n, _ := f.Read(buf)
					_ = f.Close()
					if n > 0 {
						mimeType = http.DetectContentType(buf[:n])
					}
				}
				if mimeType == "" {
					mimeType = "application/octet-stream"
				}
			}
		}

		item := map[string]any{
			"name":   entry.Name(),
			"is_dir": entry.IsDir(),
			"size":   size,
			"mime":   mimeType,
		}
		folderContent = append(folderContent, item)
	}

	return folderContent, nil
}

func serveFile(c *gin.Context, root *os.Root, filePath string) {
	f, err := root.Open(filePath)
	if err != nil {
		logUnlessNotExist(c, "get file: open failed", err)
		http.NotFound(c.Writer, c.Request)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(c.Writer, c.Request)
		return
	}

	setFileHeaders(c.Writer.Header(), info.Name())
	http.ServeContent(c.Writer, c.Request, info.Name(), info.ModTime(), f)
}

// logUnlessNotExist is for failures the client sees as "not found" or empty.
func logUnlessNotExist(c *gin.Context, msg string, err error) {
	if !errors.Is(err, fs.ErrNotExist) {
		slog.WarnContext(c.Request.Context(), msg, "error", err)
	}
}

func move(root *os.Root, oldPath, newPath string) error {
	if _, err := root.Stat(oldPath); err != nil {
		return err
	}

	if _, err := root.Stat(newPath); err == nil {
		return errDestinationExists
	}

	return root.Rename(oldPath, newPath)
}

func openCallerSpace(c *gin.Context) (*os.Root, error) {
	return openSpace(utils.GetUserID(c), NormalFile)
}

// storageRootOverride lets tests redirect the storage root to a temp dir.
var storageRootOverride string

func GetStorageRoot() (string, error) {
	if storageRootOverride != "" {
		return storageRootOverride, nil
	}

	// 獲取專案根目錄路徑
	projectRoot, err := getProjectRoot()
	if err != nil {
		return "", err
	}

	// 返回專案根目錄的 storage 子目錄
	return filepath.Join(projectRoot, "storage"), nil
}

// getProjectRoot 獲取專案根目錄路徑
// 通過尋找 go.mod 檔案來確定專案根目錄
func getProjectRoot() (string, error) {
	// 從當前工作目錄開始
	currentDir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	// 向上尋找包含 go.mod 的目錄
	for {
		goModPath := filepath.Join(currentDir, "go.mod")
		if _, err := os.Stat(goModPath); err == nil {
			return currentDir, nil
		}

		// 移動到父目錄
		parentDir := filepath.Dir(currentDir)
		if parentDir == currentDir {
			// 已經到達根目錄，但沒有找到 go.mod
			break
		}
		currentDir = parentDir
	}

	// 如果找不到 go.mod，返回當前工作目錄
	return os.Getwd()
}
