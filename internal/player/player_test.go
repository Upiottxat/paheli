package player

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"paheli/internal/llm"
	"paheli/internal/news"
	"paheli/internal/schema"
)

type recordingLLM struct {
	inputs  []PlayerInput
	rawUser []string
	replies []guessResponse
	errAt   int // 1-indexed call to fail, 0 = never
	calls   int
}

func (r *recordingLLM) ChatJSON(_ context.Context, req llm.Request, out any) error {
	r.calls++
	if r.errAt > 0 && r.calls == r.errAt {
		return errors.New("llm failed")
	}
	r.rawUser = append(r.rawUser, req.User)
	var in PlayerInput
	if err := json.Unmarshal([]byte(req.User), &in); err != nil {
		return err
	}
	r.inputs = append(r.inputs, in)
	rep := guessResponse{Word: "", Guess: ""}
	if r.calls-1 < len(r.replies) {
		rep = r.replies[r.calls-1]
	}
	b, _ := json.Marshal(rep)
	return json.Unmarshal(b, out)
}

func samplePuzzleAndNews(t *testing.T) (schema.Puzzle, news.DayBundle) {
	t.Helper()
	p, err := schema.LoadPuzzle(filepath.Join("..", "..", "sample_puzzle.json"))
	if err != nil {
		t.Fatalf("load sample puzzle: %v", err)
	}
	b := news.DayBundle{
		Date:     p.NewsDate,
		Provider: "test",
		Articles: []news.Article{
			{Title: "Last-ball cricket win", Topic: "sports", Body: "SPORTS_ONLY_BODY"},
			{Title: "Space preview record", Topic: "entertainment", Body: "ENTERTAINMENT_ONLY_BODY"},
			{Title: "City spending plan", Topic: "current_affairs", Body: "CURRENT_AFFAIRS_ONLY_BODY"},
		},
	}
	return p, b
}

func TestPlayPersonaBlindnessAndCrossingReveal(t *testing.T) {
	p, b := samplePuzzleAndNews(t)
	rec := &recordingLLM{
		replies: []guessResponse{
			{Word: "1D", Guess: "TRAILER"}, // correct -> reveals crossing letters on 3A (starts with A at col 1? No, 1D row 3 col 1 is 'A'!)
			{Word: "3A", Guess: "ALBUM"},
			{Word: "BAD_ID", Guess: "WRONG"}, // invalid ID -> harness falls back to first remaining word (2D)
			{Word: "4D", Guess: ""},
			{Word: "5D", Guess: ""}, // 3rd miss in a row for sports_fan -> must stop!
			{Word: "6D", Guess: "MERGER"},
		},
	}

	agent := New(rec, "gpt-test")
	play, err := agent.PlayPersona(context.Background(), "sports_fan", p, b)
	if err != nil {
		t.Fatalf("PlayPersona failed: %v", err)
	}
	if play.WordsSolved != 2 || !play.GaveUp || len(play.Attempts) != 5 {
		t.Fatalf("unexpected play result: %+v", play)
	}

	// Verify strict blindness: no answer, topic, or source URL in outbound prompt.
	firstPayload := rec.rawUser[0]
	for _, w := range p.Words {
		if strings.Contains(firstPayload, w.Answer) {
			t.Fatalf("answer %q leaked in player prompt", w.Answer)
		}
		if strings.Contains(firstPayload, w.Source.URL) {
			t.Fatalf("source URL %q leaked in player prompt", w.Source.URL)
		}
	}
	if strings.Contains(firstPayload, "ENTERTAINMENT_ONLY_BODY") || strings.Contains(firstPayload, "CURRENT_AFFAIRS_ONLY_BODY") {
		t.Fatal("non-favourite article body leaked to sports_fan")
	}
	if !strings.Contains(firstPayload, "SPORTS_ONLY_BODY") {
		t.Fatal("sports_fan should receive sports full article body")
	}

	// Verify crossing letter reveal: after solving 1D ("TRAILER"), 3A must show "A____" on turn 2.
	found3A := false
	for _, c := range rec.inputs[1].Unsolved {
		if c.ID == "3A" {
			found3A = true
			if c.Pattern != "A____" {
				t.Fatalf("expected 3A pattern A____ after solving 1D, got %q", c.Pattern)
			}
		}
	}
	if !found3A {
		t.Fatal("expected 3A to still be unsolved on turn 2")
	}
}

func TestPlayAllValidatesAgainstSchema(t *testing.T) {
	p, b := samplePuzzleAndNews(t)
	// Always pass empty guess so each persona hits its exact miss limit: 3, 4, 6.
	rec := &recordingLLM{}
	agent := New(rec, "gpt-test")
	plays, err := agent.PlayAll(context.Background(), p, b)
	if err != nil {
		t.Fatalf("PlayAll failed: %v", err)
	}
	if len(plays) != 3 {
		t.Fatalf("expected 3 plays, got %d", len(plays))
	}
	wantAttempts := []int{3, 4, 6}
	for i, pl := range plays {
		if !pl.GaveUp || pl.WordsSolved != 0 || len(pl.Attempts) != wantAttempts[i] {
			t.Fatalf("persona %s: unexpected play %+v (want %d attempts)", pl.Persona, pl, wantAttempts[i])
		}
	}
	p.Plays = plays
	if errs := schema.Validate(p); len(errs) != 0 {
		t.Fatalf("PlayAll output failed schema.Validate: %v", errs)
	}
}

func TestPlayPersonaErrors(t *testing.T) {
	p, b := samplePuzzleAndNews(t)
	agent := New(&recordingLLM{errAt: 1}, "gpt-test")
	if _, err := agent.PlayPersona(context.Background(), "unknown_fan", p, b); err == nil {
		t.Fatal("expected error for unknown persona")
	}
	if _, err := agent.PlayAll(context.Background(), p, b); err == nil {
		t.Fatal("expected error when LLM fails")
	}
}
