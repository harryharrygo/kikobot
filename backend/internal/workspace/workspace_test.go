package workspace_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikobot/backend/internal/workspace"
)

func TestWorkspaceContainmentAndUpload(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(root, "escape-link.txt")); err != nil {
		t.Fatal(err)
	}

	// Path traversal blocked.
	if _, _, err := workspace.ResolveSafePath(root, "../secret.txt"); !errors.Is(err, workspace.ErrOutsideRoot) {
		t.Fatalf("expected ErrOutsideRoot for ../ traversal, got %v", err)
	}
	// Symlink escape blocked.
	if _, _, err := workspace.ResolveSafePath(root, "escape-link.txt"); !errors.Is(err, workspace.ErrOutsideRoot) {
		t.Fatalf("expected ErrOutsideRoot for symlink escape, got %v", err)
	}

	// Upload and preview work cleanly.
	relPath, name, _, size, isImg, err := workspace.SaveUpload(root, "notes.md", strings.NewReader("# Hello KikoBot\n"))
	if err != nil {
		t.Fatalf("save upload: %v", err)
	}
	if relPath != "uploads/notes.md" || name != "notes.md" || size != 16 || isImg {
		t.Fatalf("unexpected upload meta: %s %s %d %v", relPath, name, size, isImg)
	}

	prev, err := workspace.ReadPreview(root, relPath)
	if err != nil {
		t.Fatalf("read preview: %v", err)
	}
	if !prev.IsText || !strings.Contains(prev.Content, "Hello KikoBot") {
		t.Fatalf("unexpected preview: %+v", prev)
	}

	entries, err := workspace.ListDir(root, "uploads")
	if err != nil || len(entries) != 1 || entries[0].Name != "notes.md" {
		t.Fatalf("unexpected dir listing: %+v (err=%v)", entries, err)
	}
}
