package orchestra

import (
	"os"
	"path/filepath"
)

// ProjectRootOf is the nearest directory at or above path holding a Cavefile, or else the directory of path itself.
func ProjectRootOf(path string) string {
	if root, ok := FindProjectRoot(path); ok {
		return root
	}
	return startDir(path)
}

// FindProjectRoot is the nearest directory at or above path holding a Cavefile, if there is one.
func FindProjectRoot(path string) (string, bool) {
	for dir := startDir(path); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, DefaultCavefileName)); err == nil {
			return dir, true
		}
		if parent := filepath.Dir(dir); parent == dir {
			return "", false
		}
	}
}

func startDir(path string) string {
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return filepath.Dir(path)
	}
	return path
}
