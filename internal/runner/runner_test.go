package runner

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"paheli/internal/creator"
	"paheli/internal/news"
	"paheli/internal/policy"
	"paheli/internal/reflector"
	"paheli/internal/schema"
)

type fakeCreator struct{ sample schema.Puzzle }

func (f fakeCreator) Create(_ context.Context, puzzleID string, bundle news.DayBundle, _ creator.Brief) (schema.Puzzle, error) {
	p := f.sample
	p.PuzzleID = puzzleID
	p.NewsDate = bundle.Date
	words := make([]schema.Word, len(p.Words))
	copy(words, p.Words)
	for i := range words {
		words[i].Source.PublishedDate = bundle.Date
	}
	p.Words = words
	p.Plays = nil
	return p, nil
}

type fakePlayer struct{ plays []schema.Play }

func (f fakePlayer) PlayAll(_ context.Context, _ schema.Puzzle, _ news.DayBundle) ([]schema.Play, error) {
	return f.plays, nil
}

type fakeReflector struct{}

func (fakeReflector) Reflect(_ context.Context, current policy.CreatorPolicy, _ []reflector.RoundSummary, _ reflector.Telemetry) (reflector.Result, error) {
	diff := "easy"
	next, changes := current.ApplyPatch(policy.Patch{
		ClueDifficulty: diff,
		Rationale:      "test update",
	})
	return reflector.Result{
		Diagnosis:  "test diagnosis",
		NextPolicy: next,
		Changes:    changes,
	}, nil
}

func loadSample(t *testing.T) schema.Puzzle {
	t.Helper()
	p, err := schema.LoadPuzzle(filepath.Join("..", "..", "sample_puzzle.json"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTrainFinalAndAblation(t *testing.T) {
	sample := loadSample(t)
	eng := &Engine{
		Creator:   fakeCreator{sample: sample},
		Player:    fakePlayer{plays: sample.Plays},
		Reflector: fakeReflector{},
		LoadNews: func(_ context.Context, date string) (news.DayBundle, error) {
			return news.DayBundle{Date: date, Provider: "test"}, nil
		},
	}

	trainDir := filepath.Join(t.TempDir(), "train")
	log, finalPol, err := eng.Train(context.Background(), []string{"2026-12-25", "2026-12-26"}, trainDir)
	if err != nil {
		t.Fatalf("Train failed: %v", err)
	}
	if len(log.Rounds) != 2 || finalPol.Version != 2 {
		t.Fatalf("unexpected train result: rounds=%d v=%d", len(log.Rounds), finalPol.Version)
	}
	for _, f := range []string{"round-1.json", "round-2.json", "improvement_log.json", "improvement_log.md", "policies/policy_v0.json", "policies/policy_v2.json"} {
		if _, err := os.Stat(filepath.Join(trainDir, f)); err != nil {
			t.Fatalf("missing expected train artifact %s: %v", f, err)
		}
	}

	finalDir := filepath.Join(t.TempDir(), "final")
	puzzles, err := eng.Final(context.Background(), finalPol, []string{"2026-12-30"}, finalDir)
	if err != nil || len(puzzles) != 1 {
		t.Fatalf("Final failed: err=%v len=%d", err, len(puzzles))
	}

	ablPath := filepath.Join(finalDir, "ablation.json")
	rep, err := eng.Ablation(context.Background(), policy.DefaultV0(), finalPol, []string{"2026-12-30"}, ablPath)
	if err != nil || len(rep.Days) != 1 {
		t.Fatalf("Ablation failed: err=%v days=%d", err, len(rep.Days))
	}
	if _, err := os.Stat(ablPath); err != nil {
		t.Fatalf("missing ablation report: %v", err)
	}
}

func TestRunnerValidationErrors(t *testing.T) {
	eng := &Engine{}
	if _, _, err := eng.Train(context.Background(), nil, t.TempDir()); err == nil {
		t.Fatal("expected error for empty train dates")
	}
	if _, err := eng.Final(context.Background(), policy.DefaultV0(), nil, t.TempDir()); err == nil {
		t.Fatal("expected error for empty final dates")
	}
	if _, err := eng.Ablation(context.Background(), policy.DefaultV0(), policy.DefaultV0(), nil, ""); err == nil {
		t.Fatal("expected error for empty ablation dates")
	}
}
