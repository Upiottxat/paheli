package schema

import (
	"path/filepath"
	"strings"
	"testing"
)

func loadSample(t *testing.T) Puzzle {
	t.Helper()
	p, err := LoadPuzzle(filepath.Join("..", "..", "sample_puzzle.json"))
	if err != nil {
		t.Fatalf("load sample puzzle: %v", err)
	}
	return p
}

func containsError(errs []string, substr string) bool {
	for _, e := range errs {
		if strings.Contains(e, substr) {
			return true
		}
	}
	return false
}

func TestValidateSamplePuzzlePasses(t *testing.T) {
	p := loadSample(t)
	if errs := Validate(p); len(errs) != 0 {
		t.Fatalf("expected 0 errors on sample_puzzle.json, got: %v", errs)
	}
}

func TestValidateFailures(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Puzzle)
		expect string
	}{
		{
			name:   "wrong grid rows",
			mutate: func(p *Puzzle) { p.Grid = p.Grid[:8] },
			expect: "grid must be 9 strings",
		},
		{
			name:   "lowercase char in grid",
			mutate: func(p *Puzzle) { p.Grid[0] = "t#####W##" },
			expect: "grid must be 9 strings",
		},
		{
			name:   "word count mismatch",
			mutate: func(p *Puzzle) { p.Words = p.Words[:7] },
			expect: "need exactly 8 words",
		},
		{
			name:   "duplicate answer",
			mutate: func(p *Puzzle) { p.Words[1].Answer = p.Words[0].Answer },
			expect: "duplicate answer",
		},
		{
			name:   "short answer",
			mutate: func(p *Puzzle) { p.Words[0].Answer = "AB" },
			expect: "shorter than 3 letters",
		},
		{
			name:   "unknown topic",
			mutate: func(p *Puzzle) { p.Words[0].Topic = "weather" },
			expect: "unknown topic",
		},
		{
			name:   "clue contains answer",
			mutate: func(p *Puzzle) { p.Words[0].Clue = "A big T-R-A-I-L-E-R drop" },
			expect: "clue contains the answer",
		},
		{
			name:   "bad source url",
			mutate: func(p *Puzzle) { p.Words[0].Source.URL = "ftp://example.com" },
			expect: "bad source url",
		},
		{
			name:   "mismatched published_date",
			mutate: func(p *Puzzle) { p.Words[0].Source.PublishedDate = "2026-12-29" },
			expect: "not from news_date",
		},
		{
			name:   "empty puzzle_id",
			mutate: func(p *Puzzle) { p.PuzzleID = "" },
			expect: "puzzle_id is empty",
		},
		{
			name:   "bad news_date",
			mutate: func(p *Puzzle) { p.NewsDate = "not-a-date" },
			expect: "news_date must be YYYY-MM-DD",
		},
		{
			name: "missing persona",
			mutate: func(p *Puzzle) {
				p.Plays = p.Plays[:2]
			},
			expect: "need one play per persona",
		},
		{
			name: "unknown word in attempt",
			mutate: func(p *Puzzle) {
				p.Plays[0].Attempts[0].Word = "99A"
			},
			expect: "unknown word 99A",
		},
		{
			name: "kept playing after give up",
			mutate: func(p *Puzzle) {
				p.Plays[0].Attempts = append(p.Plays[0].Attempts, Attempt{Word: "6D", Guess: "MERGER"})
			},
			expect: "kept playing after giving up",
		},
		{
			name: "gave_up mismatch",
			mutate: func(p *Puzzle) {
				p.Plays[0].GaveUp = false
			},
			expect: "gave_up does not match",
		},
		{
			name: "words_solved mismatch",
			mutate: func(p *Puzzle) {
				p.Plays[0].WordsSolved = 4
			},
			expect: "words_solved should be 5",
		},
		{
			name: "disconnected grid",
			mutate: func(p *Puzzle) {
				p.Grid = []string{
					"CAT######",
					"#########",
					"#########",
					"#########",
					"#########",
					"#########",
					"#########",
					"#########",
					"######DOG",
				}
			},
			expect: "words are not all connected",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := loadSample(t)
			tc.mutate(&p)
			errs := Validate(p)
			if !containsError(errs, tc.expect) {
				t.Fatalf("expected error containing %q, got %v", tc.expect, errs)
			}
		})
	}
}
