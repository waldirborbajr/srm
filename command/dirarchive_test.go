package command

import (
	"archive/tar"
	"compress/zlib"
	"os"
	"path/filepath"
	"testing"
)

func TestSafeRemoveAndRestoreDirectory(t *testing.T) {
	homeDir := filepath.Join(t.TempDir(), ".srm")
	parentDir := filepath.Join(t.TempDir(), "my-project")
	targetDir := filepath.Join(parentDir, "subdir-to-remove")
	nestedDir := filepath.Join(targetDir, "nested")
	emptyDir := filepath.Join(targetDir, "empty")

	if err := os.MkdirAll(nestedDir, 0o755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatalf("mkdir empty: %v", err)
	}
	rootFile := filepath.Join(targetDir, "readme.txt")
	nestedFile := filepath.Join(nestedDir, "data.txt")
	if err := os.WriteFile(rootFile, []byte("hello"), 0o644); err != nil {
		t.Fatalf("write rootFile: %v", err)
	}
	if err := os.WriteFile(nestedFile, []byte("nested-content"), 0o644); err != nil {
		t.Fatalf("write nestedFile: %v", err)
	}

	if err := srmRemoveDirectory(homeDir, targetDir, true); err != nil {
		t.Fatalf("srmRemoveDirectory safe: %v", err)
	}
	if _, err := os.Stat(targetDir); !os.IsNotExist(err) {
		t.Fatalf("expected targetDir to be removed, stat err=%v", err)
	}

	entries, err := os.ReadDir(homeDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 archive in homeDir, got len=%d err=%v", len(entries), err)
	}
	gotParent, gotName, ok := splitDirArchive(entries[0].Name())
	if !ok {
		t.Fatalf("splitDirArchive failed for %q", entries[0].Name())
	}
	if gotParent != parentDir || gotName != "subdir-to-remove" {
		t.Fatalf("unexpected decoded archive metadata: parent=%q name=%q", gotParent, gotName)
	}

	archivePath := filepath.Join(homeDir, entries[0].Name())
	if err := extractDirArchive(archivePath, gotParent); err != nil {
		t.Fatalf("extractDirArchive: %v", err)
	}

	gotRoot, err := os.ReadFile(rootFile)
	if err != nil || string(gotRoot) != "hello" {
		t.Fatalf("unexpected restored rootFile: %q err=%v", gotRoot, err)
	}
	gotNested, err := os.ReadFile(nestedFile)
	if err != nil || string(gotNested) != "nested-content" {
		t.Fatalf("unexpected restored nestedFile: %q err=%v", gotNested, err)
	}
	if info, err := os.Stat(emptyDir); err != nil || !info.IsDir() {
		t.Fatalf("expected emptyDir to be restored as directory, err=%v", err)
	}
}

func TestForceRemoveDirectoryLeavesNoArchive(t *testing.T) {
	homeDir := filepath.Join(t.TempDir(), ".srm")
	targetDir := filepath.Join(t.TempDir(), "drop-me")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatalf("mkdir targetDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if err := srmRemoveDirectory(homeDir, targetDir, false); err != nil {
		t.Fatalf("srmRemoveDirectory force: %v", err)
	}
	if _, err := os.Stat(targetDir); !os.IsNotExist(err) {
		t.Fatalf("expected targetDir removed, err=%v", err)
	}
	if _, err := os.Stat(homeDir); !os.IsNotExist(err) {
		t.Fatalf("expected no archive dir created on force remove, err=%v", err)
	}
}

func TestRemoveDirectoryRejectsUnsafePaths(t *testing.T) {
	homeDir := filepath.Join(t.TempDir(), ".srm")
	for _, p := range []string{".", "..", string(filepath.Separator)} {
		if err := srmRemoveDirectory(homeDir, p, true); err == nil {
			t.Errorf("expected error for unsafe path %q", p)
		}
	}
}

func TestExtractDirArchiveRejectsTraversal(t *testing.T) {
	tmp := t.TempDir()
	archivePath := filepath.Join(tmp, "evil.tar.zlib")
	destDir := filepath.Join(tmp, "dest")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatalf("mkdir dest: %v", err)
	}

	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatalf("create archive: %v", err)
	}
	zw := zlib.NewWriter(f)
	tw := tar.NewWriter(zw)
	payload := []byte("boom")
	if err := tw.WriteHeader(&tar.Header{
		Name: "../escape.txt",
		Mode: 0o644,
		Size: int64(len(payload)),
	}); err != nil {
		t.Fatalf("write header: %v", err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatalf("write payload: %v", err)
	}
	_ = tw.Close()
	_ = zw.Close()
	_ = f.Close()

	if err := extractDirArchive(archivePath, destDir); err == nil {
		t.Fatalf("expected traversal error")
	}
	if _, err := os.Stat(filepath.Join(tmp, "escape.txt")); !os.IsNotExist(err) {
		t.Fatalf("traversal file was written")
	}
}
