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

	// Render markdown when no policy changes occurred.
	md := renderMarkdown(ImprovementLog{
		Rounds: []RoundLog{{Round: 1, NewsDate: "2026-12-25", Scores: map[string]int{}, GaveUp: map[string]bool{"sports_fan": true}}},
	})
	if md == "" {
		t.Fatal("expected non-empty markdown")
	}
}

func TestRunnerDependencyErrors(t *testing.T) {
	errBoom := os.ErrNotExist
	badNews := &Engine{
		LoadNews: func(_ context.Context, _ string) (news.DayBundle, error) { return news.DayBundle{}, errBoom },
	}
	if _, _, err := badNews.Train(context.Background(), []string{"2026-12-25"}, t.TempDir()); err == nil {
		t.Fatal("expected Train LoadNews error")
	}
	if _, err := badNews.Final(context.Background(), policy.DefaultV0(), []string{"2026-12-25"}, t.TempDir()); err == nil {
		t.Fatal("expected Final LoadNews error")
	}
	if _, err := badNews.Ablation(context.Background(), policy.DefaultV0(), policy.DefaultV0(), []string{"2026-12-25"}, ""); err == nil {
		t.Fatal("expected Ablation LoadNews error")
	}

	okNews := func(_ context.Context, date string) (news.DayBundle, error) {
		return news.DayBundle{Date: date}, nil
	}
	badCreator := &Engine{Creator: errCreator{}, LoadNews: okNews}
	if _, _, err := badCreator.Train(context.Background(), []string{"2026-12-25"}, t.TempDir()); err == nil {
		t.Fatal("expected Train Creator error")
	}
	if _, err := badCreator.Final(context.Background(), policy.DefaultV0(), []string{"2026-12-25"}, t.TempDir()); err == nil {
		t.Fatal("expected Final Creator error")
	}
	if _, err := badCreator.Ablation(context.Background(), policy.DefaultV0(), policy.DefaultV0(), []string{"2026-12-25"}, ""); err == nil {
		t.Fatal("expected Ablation Creator error")
	}

	sample := loadSample(t)
	badPlayer := &Engine{Creator: fakeCreator{sample: sample}, Player: errPlayer{}, LoadNews: okNews}
	if _, _, err := badPlayer.Train(context.Background(), []string{"2026-12-25"}, t.TempDir()); err == nil {
		t.Fatal("expected Train Player error")
	}

	badReflector := &Engine{Creator: fakeCreator{sample: sample}, Player: fakePlayer{plays: sample.Plays}, Reflector: errReflector{}, LoadNews: okNews}
	if _, _, err := badReflector.Train(context.Background(), []string{"2026-12-25"}, t.TempDir()); err == nil {
		t.Fatal("expected Train Reflector error")
	}
}

type errCreator struct{}

func (errCreator) Create(_ context.Context, _ string, _ news.DayBundle, _ creator.Brief) (schema.Puzzle, error) {
	return schema.Puzzle{}, os.ErrInvalid
}

type errPlayer struct{}

func (errPlayer) PlayAll(_ context.Context, _ schema.Puzzle, _ news.DayBundle) ([]schema.Play, error) {
	return nil, os.ErrInvalid
}

type errReflector struct{}

func (errReflector) Reflect(_ context.Context, _ policy.CreatorPolicy, _ []reflector.RoundSummary, _ reflector.Telemetry) (reflector.Result, error) {
	return reflector.Result{}, os.ErrInvalid
}
