package summary

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func LoadSeen(path string) (map[string]struct{}, error) {
	seen := make(map[string]struct{})

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return seen, nil
		}
		return nil, fmt.Errorf("read seen file: %w", err)
	}

	for i, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if line == "" {
			continue
		}
		if !isLowerHex64(line) {
			return nil, fmt.Errorf("invalid seen file entry at line %d", i+1)
		}
		seen[line] = struct{}{}
	}

	return seen, nil
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isLowerHex := c >= 'a' && c <= 'f'
		if !isDigit && !isLowerHex {
			return false
		}
	}
	return true
}

func SaveSeen(path string, seen map[string]struct{}) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create seen directory: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".mygotracer-seen-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp seen file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	for _, id := range slices.Sorted(maps.Keys(seen)) {
		if _, err := tmp.WriteString(id + "\n"); err != nil {
			tmp.Close()
			return fmt.Errorf("write temp seen file: %w", err)
		}
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync temp seen file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp seen file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename seen file: %w", err)
	}
	return nil
}
