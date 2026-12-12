package storage

// Never filepath.Join a user-supplied path onto a directory: resolve it through
// an os.Root. See docs/adr/0002-confine-storage-paths-with-os-root.md.

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var errInvalidPath = errors.New("invalid path")

const spaceRootPath = "."

// The canonical form stops upload locks being dodged by respelling a path.
// IsLocal is only there to answer 400; os.Root is the security boundary.
// Trim before Clean, or "/../x" would silently become "/x".
func normalizePath(userPath string) (string, error) {
	rel := path.Clean(strings.TrimLeft(userPath, "/"))
	if !filepath.IsLocal(rel) {
		return "", errInvalidPath
	}
	return rel, nil
}

func normalizeEntryPath(userPath string) (string, error) {
	rel, err := normalizePath(userPath)
	if err != nil {
		return "", err
	}
	if rel == spaceRootPath {
		return "", errInvalidPath
	}
	return rel, nil
}

type FileType uint8

const (
	NormalFile FileType = iota
	MetadataFile
)

func spaceDir(userID uint, fileType FileType) (string, error) {
	storageRoot, err := GetStorageRoot()
	if err != nil {
		return "", err
	}

	var area string
	switch fileType {
	case NormalFile:
		area = "data"
	case MetadataFile:
		area = "meta"
	default:
		return "", fmt.Errorf("unknown file type: %d", fileType)
	}

	return filepath.Join(storageRoot, area, fmt.Sprintf("%d", userID)), nil
}

func openSpace(userID uint, fileType FileType) (*os.Root, error) {
	dir, err := spaceDir(userID, fileType)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, os.ModePerm); err != nil {
		return nil, err
	}
	return os.OpenRoot(dir)
}
