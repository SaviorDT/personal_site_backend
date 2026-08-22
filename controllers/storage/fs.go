package storage

import (
	"os"
)

type fileSystem interface {
    Create(name string) (*os.File, error)
    Remove(name string) error
    OpenFile(name string, flag int, perm os.FileMode) (*os.File, error)
}

type defaultFS struct{}

func (fs defaultFS) Create(name string) (*os.File, error) {
	return os.Create(name)
}

func (fs defaultFS) Remove(name string) error {
	return os.Remove(name)
}

func (fs defaultFS) OpenFile(name string, flag int, perm os.FileMode) (*os.File, error) {
	return os.OpenFile(name, flag, perm)
}