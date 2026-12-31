//go:build js

package hostfs

import (
	"os"
	"path/filepath"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/helper/chroot"
)

// New returns the host's files rooted at root, through package os.
func New(root string) billy.Filesystem {
	return chroot.New(host{}, root)
}

// host is the whole file tree through package os, by absolute paths.
type host struct{}

func (host) Create(name string) (billy.File, error) {
	return host{}.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o666)
}

func (host) Open(name string) (billy.File, error) {
	return host{}.OpenFile(name, os.O_RDONLY, 0)
}

func (host) OpenFile(name string, flag int, perm os.FileMode) (billy.File, error) {
	if flag&os.O_CREATE != 0 {
		if err := os.MkdirAll(filepath.Dir(name), 0o777); err != nil {
			return nil, err
		}
	}
	f, err := os.OpenFile(name, flag, perm)
	if err != nil {
		return nil, err
	}
	return file{f}, nil
}

func (host) Stat(name string) (os.FileInfo, error) { return os.Stat(name) }

func (host) Rename(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o777); err != nil {
		return err
	}
	return os.Rename(from, to)
}

func (host) Remove(name string) error { return os.Remove(name) }

func (host) Join(elem ...string) string { return filepath.Join(elem...) }

func (host) TempFile(dir, prefix string) (billy.File, error) {
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, prefix)
	if err != nil {
		return nil, err
	}
	return file{f}, nil
}

func (host) ReadDir(path string) ([]os.FileInfo, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	infos := make([]os.FileInfo, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		infos = append(infos, info)
	}
	return infos, nil
}

func (host) MkdirAll(path string, perm os.FileMode) error { return os.MkdirAll(path, perm) }

func (host) Lstat(name string) (os.FileInfo, error) { return os.Lstat(name) }

func (host) Symlink(target, link string) error { return os.Symlink(target, link) }

func (host) Readlink(link string) (string, error) { return os.Readlink(link) }

func (h host) Chroot(path string) (billy.Filesystem, error) { return chroot.New(h, path), nil }

func (host) Root() string { return string(filepath.Separator) }

// file is an *os.File as billy wants it; locks are not needed in the browser.
type file struct{ *os.File }

func (file) Lock() error   { return nil }
func (file) Unlock() error { return nil }
