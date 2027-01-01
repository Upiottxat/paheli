package policy

import (
	"os"
	"path/filepath"
	"testing"

	"paheli/internal/schema"
)

func floatPtr(v float64) *float64 { return &v }
func intPtr(v int) *int           { return &v }

func TestDefaultV0AndToBrief(t *testing.T) {
	p := DefaultV0()
	sum := 0
	for _, v := range p.TopicTargets {
		sum += v
	}
	if sum != schema.WordCount || p.Version != 0 {
		t.Fatalf("unexpected v0 policy: %+v", p)
	}
	brief := p.ToBrief()
	if brief.ClueDifficulty != "medium" || brief.TargetHeadlineShare != 0.50 {
		t.Fatalf("unexpected brief: %+v", brief)
	}
}

func TestApplyPatchGuardrailsAndDiff(t *testing.T) {
	base := DefaultV0()
	patch := Patch{
		TopicTargets: map[string]int{
			"sports":          6, // must clamp to +1 (2 -> 3)
			"entertainment":   6, // must clamp to +1 (2 -> 3)
			"current_affairs": 2,
			"other":           0, // must clamp to -1 (2 -> 1)
		},
		TargetHeadlineShare: floatPtr(0.99), // must clamp to +0.20 (0.50 -> 0.70)
		MinWordLength:       intPtr(9),
		MaxWordLength:       intPtr(6), // triggers Min <= Max adjustment
		ClueDifficulty:      "EASY",
		ClueRules:           []string{"r1", "", "r2", "r3", "r4", "r5", "r6", "r7", "r8", "r9"},
		CandidateRules:      []string{"c1", "c2"},
		Rationale:           "Sports and entertainment need slight boost.",
	}

	next, changes := base.ApplyPatch(patch)
	if next.Version != 1 {
		t.Fatalf("expected version 1, got %d", next.Version)
	}
	total := 0
	for _, v := range next.TopicTargets {
		total += v
	}
	if total != schema.WordCount {
		t.Fatalf("expected topics to sum to 8, got %d (%+v)", total, next.TopicTargets)
	}
	if next.TargetHeadlineShare != 0.70 {
		t.Fatalf("expected clamped headline share 0.70, got %.2f", next.TargetHeadlineShare)
	}
	if next.MinWordLength > next.MaxWordLength {
		t.Fatalf("expected min <= max, got %d > %d", next.MinWordLength, next.MaxWordLength)
	}
	if next.ClueDifficulty != "easy" {
		t.Fatalf("expected easy difficulty, got %q", next.ClueDifficulty)
	}
	if len(next.ClueRules) != maxRules {
		t.Fatalf("expected capped clue rules (%d), got %d", maxRules, len(next.ClueRules))
	}
	if len(changes) == 0 {
		t.Fatal("expected non-empty field changes")
	}
}

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policies", "v0.json")
	in := DefaultV0()
	if err := Save(path, in); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if got.Version != in.Version || got.ClueDifficulty != in.ClueDifficulty {
		t.Fatalf("unexpected loaded policy: %+v", got)
	}

	if _, err := Load(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("expected error for missing file")
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}
