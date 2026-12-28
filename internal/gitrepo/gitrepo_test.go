package gitrepo_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/JadenRazo/llm-lint/internal/gitrepo"
	"github.com/JadenRazo/llm-lint/internal/testutil"
)

var missing = plumbing.NewHash("1234567890123456789012345678901234567890")

func repoWithCommit(t *testing.T) string {
	t.Helper()
	root := testutil.InitRepo(t)
	testutil.Git(t, root, "commit", "-q", "--allow-empty", "-m", "feat: x")
	return root
}

func borrow(t *testing.T, root, from string) {
	t.Helper()
	info := filepath.Join(root, ".git", "objects", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(info, "alternates"), []byte(from+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustReadHead(t *testing.T, root string) {
	t.Helper()
	repo, err := gitrepo.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CommitObject(head.Hash()); err != nil {
		t.Errorf("read the commit at HEAD: %v", err)
	}
	if _, err := repo.CommitObject(missing); err == nil {
		t.Error("want an error for a missing object")
	}
}

func TestOpen_StoreThatBorrowsFromItself(t *testing.T) {
	root := repoWithCommit(t)
	borrow(t, root, ".")
	mustReadHead(t, root)

	other := repoWithCommit(t)
	borrow(t, root, filepath.ToSlash(filepath.Join(other, ".git", "objects")))
	borrow(t, other, filepath.ToSlash(filepath.Join(root, ".git", "objects")))
	mustReadHead(t, root)
}

func TestOpen_BorrowedStores(t *testing.T) {
	// first <- second <- third, each with the commits of the one before.
	dir := t.TempDir()
	first := repoWithCommit(t)
	second, third := filepath.Join(dir, "second"), filepath.Join(dir, "third")
	testutil.Git(t, dir, "clone", "-q", "--shared", first, second)
	testutil.Git(t, dir, "clone", "-q", "--shared", second, third)
	mustReadHead(t, second)
	mustReadHead(t, third)

	repo, err := gitrepo.Open(third)
	if err != nil {
		t.Fatal(err)
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := repo.ResolveRevision(plumbing.Revision(head.Hash().String()[:9])); err != nil || *got != head.Hash() {
		t.Errorf("short ID of a borrowed commit: got %v, %v", got, err)
	}
	if err := repo.Close(); err != nil {
		t.Error(err)
	}

	// A relative path starts at the object directory, also when the scan runs
	// in a linked worktree, which has no objects of its own.
	rel, err := filepath.Rel(filepath.Join(second, ".git", "objects"), filepath.Join(first, ".git", "objects"))
	if err != nil {
		t.Fatal(err)
	}
	borrow(t, second, filepath.ToSlash(rel))
	worktree := filepath.Join(dir, "worktree")
	testutil.Git(t, second, "worktree", "add", "-q", "--detach", worktree)
	mustReadHead(t, second)
	mustReadHead(t, worktree)

	borrow(t, second, "/does/not/exist/objects")
	repo, err = gitrepo.Open(second)
	if err != nil {
		t.Fatalf("a missing store must not stop the scan: %v", err)
	}
	if err := repo.Close(); err != nil {
		t.Error(err)
	}
}
