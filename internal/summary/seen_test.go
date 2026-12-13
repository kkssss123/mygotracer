package summary

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLoadSeen(t *testing.T) {
	h := NewClientHasher("test-salt")
	validID := h.Hash("10.0.0.1")
	validID2 := h.Hash("10.0.0.2")

	t.Run("accepts empty lines and CRLF", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "valid.txt")
		content := "\n" + validID + "\r\n\n" + validID2 + "\n"
		if err := os.WriteFile(p, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}

		got, err := LoadSeen(p)
		if err != nil {
			t.Fatalf("LoadSeen failed: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("len(got) = %d, want 2", len(got))
		}
	})

	t.Run("load fails when target is a directory", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := LoadSeen(dir); err == nil {
			t.Errorf("LoadSeen(dir) = nil error, want error")
		}
	})

	invalidCases := []struct {
		name    string
		content string
	}{
		{name: "leading space", content: " " + validID + "\n"},
		{name: "trailing space", content: validID + " \n"},
		{name: "trailing tab", content: validID + "\t\n"},
		{name: "whitespace-only line", content: validID + "\n   \n"},
		{name: "tab-only line", content: "\t\n"},
		{name: "uppercase hex", content: strings.ToUpper(validID) + "\n"},
		{name: "short hex", content: validID[:63] + "\n"},
		{name: "long hex", content: validID + "a\n"},
		{name: "non-hex character", content: validID[:63] + "g\n"},
		{name: "stray carriage return", content: validID[:32] + "\r" + validID[32:] + "\n"},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "invalid.txt")
			if err := os.WriteFile(p, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}

			if _, err := LoadSeen(p); err == nil {
				t.Errorf("LoadSeen(%s) = nil error, want validation error", tc.name)
			}
		})
	}
}

func TestSaveSeen(t *testing.T) {
	h := NewClientHasher("test-salt")
	id1 := h.Hash("10.0.0.1")
	id2 := h.Hash("10.0.0.2")

	t.Run("overwrites existing seen file atomically", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "seen.txt")

		if err := SaveSeen(p, map[string]struct{}{id1: {}}); err != nil {
			t.Fatalf("initial SaveSeen failed: %v", err)
		}
		if err := SaveSeen(p, map[string]struct{}{id1: {}, id2: {}}); err != nil {
			t.Fatalf("overwrite SaveSeen failed: %v", err)
		}

		got, err := LoadSeen(p)
		if err != nil {
			t.Fatalf("LoadSeen after overwrite failed: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("len(got) = %d, want 2", len(got))
		}
		if _, ok := got[id2]; !ok {
			t.Errorf("expected overwritten file to contain id2")
		}
	})

	t.Run("save fails when target path is an existing directory", func(t *testing.T) {
		dir := t.TempDir()
		targetDir := filepath.Join(dir, "seen-dir")
		if err := os.Mkdir(targetDir, 0700); err != nil {
			t.Fatal(err)
		}

		if err := SaveSeen(targetDir, map[string]struct{}{id1: {}}); err == nil {
			t.Errorf("SaveSeen(existing dir) = nil error, want rename/write error")
		}

		matches, _ := filepath.Glob(filepath.Join(dir, ".mygotracer-seen-*.tmp"))
		if len(matches) != 0 {
			t.Errorf("leftover temp files after failed rename: %v", matches)
		}
	})

	t.Run("save fails when parent path is a regular file", func(t *testing.T) {
		dir := t.TempDir()
		notADir := filepath.Join(dir, "file.txt")
		if err := os.WriteFile(notADir, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}

		if err := SaveSeen(filepath.Join(notADir, "seen.txt"), map[string]struct{}{id1: {}}); err == nil {
			t.Errorf("SaveSeen under regular file = nil error, want error")
		}
	})
}

func TestSeenFile_LoadSaveAndValidation(t *testing.T) {
	dir := t.TempDir()
	seenPath := filepath.Join(dir, "sub", "seen.txt")

	seen, err := LoadSeen(seenPath)
	if err != nil || len(seen) != 0 {
		t.Fatalf("LoadSeen(missing) = (%v, %v), want empty nil", seen, err)
	}

	h := NewClientHasher("test-salt")
	idA := h.Hash("10.0.0.1")
	idB := h.Hash("10.0.0.2")
	seen[idA] = struct{}{}
	seen[idB] = struct{}{}

	if err := SaveSeen(seenPath, seen); err != nil {
		t.Fatalf("SaveSeen failed: %v", err)
	}

	info, err := os.Stat(seenPath)
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}
	wantPerm := os.FileMode(0600)
	if runtime.GOOS == "windows" {
		wantPerm = 0666
	}
	if perm := info.Mode().Perm(); perm != wantPerm {
		t.Errorf("seen file perm = %o, want %o", perm, wantPerm)
	}

	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(seenPath), ".mygotracer-seen-*.tmp"))
	if len(matches) != 0 {
		t.Errorf("leftover temp files: %v", matches)
	}

	reloaded, err := LoadSeen(seenPath)
	if err != nil || len(reloaded) != 2 {
		t.Fatalf("LoadSeen(reloaded) = (%v, %v), want 2 items", reloaded, err)
	}
}
