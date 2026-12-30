package langsrv

import (
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/memfs"
	billyutil "github.com/go-git/go-billy/v5/util"
)

func TestOverlayFSReadsOverlayAndDisk(t *testing.T) {
	base := memfs.New()
	writeFile(t, base, "root/disk.zirr", "disk")

	docs := newDocumentStore()
	docs.Open("root/unsaved.zirr", 1, "mem")

	fs := newOverlayFS(base, docs)

	memFile, err := fs.Open("root/unsaved.zirr")
	if err != nil {
		t.Fatalf("open overlay file: %v", err)
	}
	memContents := readAll(t, memFile)
	if memContents != "mem" {
		t.Fatalf("unexpected overlay content: %q", memContents)
	}

	diskFile, err := fs.Open("root/disk.zirr")
	if err != nil {
		t.Fatalf("open disk file: %v", err)
	}
	diskContents := readAll(t, diskFile)
	if diskContents != "disk" {
		t.Fatalf("unexpected disk content: %q", diskContents)
	}
}

func TestOverlayFSReadDirIncludesOverlay(t *testing.T) {
	base := memfs.New()
	writeFile(t, base, "root/disk.zirr", "disk")

	docs := newDocumentStore()
	docs.Open("root/unsaved.zirr", 1, "mem")

	fs := newOverlayFS(base, docs)
	entries, err := fs.ReadDir("root")
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}

	names := make(map[string]bool, len(entries))
	for _, entry := range entries {
		names[entry.Name()] = true
	}
	if !names["disk.zirr"] {
		t.Fatalf("expected disk.zirr in ReadDir")
	}
	if !names["unsaved.zirr"] {
		t.Fatalf("expected unsaved.zirr in ReadDir")
	}
}

func TestOverlayFSStatUsesOverlay(t *testing.T) {
	base := memfs.New()
	docs := newDocumentStore()
	docs.Open("root/unsaved.zirr", 1, "mem")

	fs := newOverlayFS(base, docs)
	info, err := fs.Stat("root/unsaved.zirr")
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Size() != 3 {
		t.Fatalf("expected size 3, got %d", info.Size())
	}
}

// A walk lists an unsaved buffer through ReadDir and then Lstats it; module discovery crashed on the nil info that came back.
func TestOverlayFSWalkSeesUnsavedBuffer(t *testing.T) {
	base := memfs.New()
	writeFile(t, base, "root/disk.zirr", "disk")
	docs := newDocumentStore()
	docs.Open("root/unsaved.zirr", 1, "mem")
	fs := newOverlayFS(base, docs)

	var walked []string
	err := billyutil.Walk(fs, "root", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		walked = append(walked, path)
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if want := "[root root/disk.zirr root/unsaved.zirr]"; fmt.Sprint(walked) != want {
		t.Fatalf("walked %v, want %s", walked, want)
	}
}

// Module discovery chroots into each module's folder; a chrooted overlay must still serve the open buffers under it.
func TestOverlayFSChrootSeesOpenBuffers(t *testing.T) {
	base := memfs.New()
	writeFile(t, base, "root/disk.zirr", "disk")
	docs := newDocumentStore()
	docs.Open("root/disk.zirr", 1, "edited")
	fs := newOverlayFS(base, docs)

	sub, err := fs.(billy.Chroot).Chroot("root")
	if err != nil {
		t.Fatal(err)
	}
	file, err := sub.Open("disk.zirr")
	if err != nil {
		t.Fatal(err)
	}
	if got := readAll(t, file); got != "edited" {
		t.Fatalf("chrooted overlay read %q, want the open buffer", got)
	}
	if info, err := sub.Stat("disk.zirr"); err != nil || info.Size() != int64(len("edited")) {
		t.Fatalf("chrooted Stat: %v, %v", info, err)
	}
}

func writeFile(t *testing.T, fs billy.Filesystem, path string, contents string) {
	t.Helper()
	if err := fs.MkdirAll("root", 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	file, err := fs.Create(path)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := file.Write([]byte(contents)); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func readAll(t *testing.T, file billy.File) string {
	t.Helper()
	defer func() {
		_ = file.Close()
	}()
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(data)
}
