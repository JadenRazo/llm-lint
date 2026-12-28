//go:build unix

package gitrepo_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A test that hangs here opened the pipe.
func TestOpen_AlternatesIsANamedPipe(t *testing.T) {
	root := repoWithCommit(t)
	info := filepath.Join(root, ".git", "objects", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(info, "alternates"), 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	mustReadHead(t, root)
}
