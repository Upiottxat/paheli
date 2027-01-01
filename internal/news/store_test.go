package news

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndLoadBundle(t *testing.T) {
	dir := t.TempDir()
	in := DayBundle{
		Date:     "2026-12-30",
		Provider: "guardian",
		Articles: []Article{
			{
				ID:            "a1",
				Title:         "Match report",
				URL:           "https://example.com/match",
				PublishedDate: "2026-12-30",
				Topic:         "sports",
				Body:          "Full body text",
				FullText:      true,
				SourceName:    "The Guardian",
			},
		},
	}

	if err := SaveBundle(dir, in); err != nil {
		t.Fatalf("SaveBundle failed: %v", err)
	}
	got, err := LoadBundle(dir, "2026-12-30")
	if err != nil {
		t.Fatalf("LoadBundle failed: %v", err)
	}
	if got.Date != in.Date || got.Provider != in.Provider || len(got.Articles) != 1 {
		t.Fatalf("unexpected reloaded bundle: %+v", got)
	}
	if got.Articles[0].Title != "Match report" {
		t.Fatalf("unexpected title: %q", got.Articles[0].Title)
	}
}

func TestStoreErrors(t *testing.T) {
	dir := t.TempDir()
	if err := SaveBundle(dir, DayBundle{Date: "bad-date"}); err == nil {
		t.Fatal("expected error for invalid date")
	}
	if _, err := LoadBundle(dir, "2026-12-30"); err == nil {
		t.Fatal("expected error for missing bundle")
	}
	bad := filepath.Join(dir, "2026-12-30.json")
	if err := os.WriteFile(bad, []byte("{bad json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadBundle(dir, "2026-12-30"); err == nil {
		t.Fatal("expected error for malformed JSON")
	}
}
