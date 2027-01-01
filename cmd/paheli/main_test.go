package main

import (
	"context"
	"path/filepath"
	"testing"
)

func TestParseDates(t *testing.T) {
	dates, err := parseDates("2026-12-25, 2026-12-26")
	if err != nil || len(dates) != 2 {
		t.Fatalf("unexpected parseDates result: %v %v", dates, err)
	}
	if _, err := parseDates(""); err == nil {
		t.Fatal("expected error for empty dates")
	}
	if _, err := parseDates("not-a-date"); err == nil {
		t.Fatal("expected error for bad date")
	}
}

func TestRunValidateAndDispatchErrors(t *testing.T) {
	sample := filepath.Join("..", "..", "sample_puzzle.json")
	if err := run(context.Background(), []string{"validate", sample}); err != nil {
		t.Fatalf("validate sample failed: %v", err)
	}
	if err := run(context.Background(), nil); err == nil {
		t.Fatal("expected usage error")
	}
	if err := run(context.Background(), []string{"unknown"}); err == nil {
		t.Fatal("expected unknown command error")
	}
	if err := run(context.Background(), []string{"validate"}); err == nil {
		t.Fatal("expected error for missing validate args")
	}
	if err := run(context.Background(), []string{"validate", filepath.Join(t.TempDir(), "missing.json")}); err == nil {
		t.Fatal("expected error for missing puzzle file")
	}
}
