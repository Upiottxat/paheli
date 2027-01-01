package schema

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAndSavePuzzleRoundTrip(t *testing.T) {
	samplePath := filepath.Join("..", "..", "sample_puzzle.json")
	p, err := LoadPuzzle(samplePath)
	if err != nil {
		t.Fatalf("LoadPuzzle failed: %v", err)
	}
	if p.PuzzleID != "final-1" || len(p.Words) != WordCount || len(p.Plays) != 3 {
		t.Fatalf("unexpected sample puzzle fields: id=%q words=%d plays=%d", p.PuzzleID, len(p.Words), len(p.Plays))
	}

	outPath := filepath.Join(t.TempDir(), "nested", "out.json")
	if err := SavePuzzle(outPath, p); err != nil {
		t.Fatalf("SavePuzzle failed: %v", err)
	}
	reloaded, err := LoadPuzzle(outPath)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if errs := Validate(reloaded); len(errs) != 0 {
		t.Fatalf("reloaded puzzle failed validation: %v", errs)
	}
}

func TestLoadPuzzleErrors(t *testing.T) {
	if _, err := LoadPuzzle(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("expected error for missing file")
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPuzzle(bad); err == nil {
		t.Fatal("expected error for malformed JSON")
	}
}
