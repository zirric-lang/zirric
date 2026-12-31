//go:build !js

package hostfs

import (
	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/osfs"
)

// New returns the host's files rooted at root.
func New(root string) billy.Filesystem {
	return osfs.New(root)
}
