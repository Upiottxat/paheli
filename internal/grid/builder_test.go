package grid

import (
	"testing"
	"time"

	"paheli/internal/schema"
)

func sampleCandidates() []Candidate {
	src := schema.Source{
		Title:         "Daily news item",
		URL:           "https://example.com/news/item",
		PublishedDate: "2026-12-30",
	}
	return []Candidate{
		{Answer: "TRAILER", Clue: "Short film preview", Topic: "entertainment", Source: src, InHeadline: true},
		{Answer: "WICKET", Clue: "Falls on final ball", Topic: "sports", Source: src, InHeadline: true},
		{Answer: "ALBUM", Clue: "Midnight record drop", Topic: "entertainment", Source: src, InHeadline: true},
		{Answer: "BUDGET", Clue: "Annual spending plan", Topic: "current_affairs", Source: src, InHeadline: false},
		{Answer: "MEDAL", Clue: "Prize won by sprinter", Topic: "sports", Source: src, InHeadline: true},
		{Answer: "MERGER", Clue: "Two airlines become one", Topic: "current_affairs", Source: src, InHeadline: false},
		{Answer: "ACTOR", Clue: "Performer turning director", Topic: "entertainment", Source: src, InHeadline: true},
		{Answer: "SINGER", Clue: "Added five tour dates", Topic: "entertainment", Source: src, InHeadline: false},
		{Answer: "STRIKE", Clue: "Batsman hit boundary", Topic: "sports", Source: src, InHeadline: true},
		{Answer: "SUMMIT", Clue: "Leaders met in Geneva", Topic: "current_affairs", Source: src, InHeadline: true},
	}
}

func TestBuildProducesValidPuzzle(t *testing.T) {
	cands := sampleCandidates()
	gridRows, words, err := Build("final-1", "2026-12-30", cands, Options{
		TargetTopics: map[string]int{
			"sports":          3,
			"entertainment":   3,
			"current_affairs": 2,
		},
		TargetHeadlineShare: 0.6,
		MaxSolutions:        25,
		TimeBudget:          2 * time.Second,
	})
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if len(gridRows) != schema.GridSize || len(words) != schema.WordCount {
		t.Fatalf("unexpected dimensions: grid=%d words=%d", len(gridRows), len(words))
	}

	p := schema.Puzzle{
		PuzzleID: "final-1",
		NewsDate: "2026-12-30",
		Grid:     gridRows,
		Words:    words,
		Plays: []schema.Play{
			{Persona: "sports_fan", Attempts: []schema.Attempt{}, GaveUp: false, WordsSolved: 0},
			{Persona: "entertainment_fan", Attempts: []schema.Attempt{}, GaveUp: false, WordsSolved: 0},
			{Persona: "current_affairs_fan", Attempts: []schema.Attempt{}, GaveUp: false, WordsSolved: 0},
		},
	}
	if errs := schema.Validate(p); len(errs) != 0 {
		t.Fatalf("built grid failed schema.Validate: %v", errs)
	}
}

func TestBuildErrors(t *testing.T) {
	if _, _, err := Build("x", "2026-12-30", sampleCandidates()[:3], Options{}); err == nil {
		t.Fatal("expected error for fewer than 8 candidates")
	}

	// Impossible to cross: all words use disjoint letters (only Z, Q, X, etc.).
	src := schema.Source{Title: "t", URL: "https://example.com", PublishedDate: "2026-12-30"}
	impossible := []Candidate{
		{Answer: "AAA", Clue: "c1", Topic: "sports", Source: src},
		{Answer: "BBB", Clue: "c2", Topic: "sports", Source: src},
		{Answer: "CCC", Clue: "c3", Topic: "sports", Source: src},
		{Answer: "DDD", Clue: "c4", Topic: "sports", Source: src},
		{Answer: "EEE", Clue: "c5", Topic: "sports", Source: src},
		{Answer: "FFF", Clue: "c6", Topic: "sports", Source: src},
		{Answer: "GGG", Clue: "c7", Topic: "sports", Source: src},
		{Answer: "HHH", Clue: "c8", Topic: "sports", Source: src},
	}
	if _, _, err := Build("x", "2026-12-30", impossible, Options{TimeBudget: 200 * time.Millisecond}); err == nil {
		t.Fatal("expected error for unconnectable candidate pool")
	}
}
