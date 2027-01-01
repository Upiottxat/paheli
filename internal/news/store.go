package news

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// BundlePath returns the canonical cache path for a date's news bundle.
func BundlePath(dir, date string) string {
	return filepath.Join(dir, date+".json")
}

// SaveBundle writes a DayBundle as indented JSON to dir/{date}.json.
func SaveBundle(dir string, b DayBundle) error {
	if _, err := time.Parse("2006-01-02", b.Date); err != nil {
		return fmt.Errorf("news: invalid bundle date %q: %w", b.Date, err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("news: mkdir %q: %w", dir, err)
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return fmt.Errorf("news: encode bundle: %w", err)
	}
	data = append(data, '\n')
	path := BundlePath(dir, b.Date)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("news: write bundle %q: %w", path, err)
	}
	return nil
}

// LoadBundle reads a cached DayBundle from dir/{date}.json.
func LoadBundle(dir, date string) (DayBundle, error) {
	path := BundlePath(dir, date)
	data, err := os.ReadFile(path)
	if err != nil {
		return DayBundle{}, fmt.Errorf("news: read bundle %q: %w", path, err)
	}
	var b DayBundle
	if err := json.Unmarshal(data, &b); err != nil {
		return DayBundle{}, fmt.Errorf("news: decode bundle %q: %w", path, err)
	}
	return b, nil
}
