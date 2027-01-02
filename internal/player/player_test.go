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
	replies []batchResponse
	errAt   int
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
	var rep batchResponse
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
		replies: []batchResponse{
			{Attempts: []batchAttempt{
				{Word: "1D", Guess: "TRAILER"},  // correct -> reveals 'A' at start of 3A!
				{Word: "BAD_ID", Guess: "NOPE"}, // ignored safely
				{Word: "3A", Guess: ""},         // deferred to Pass 2
			}},
			{Attempts: []batchAttempt{
				{Word: "3A", Guess: "ALBUM"}, // solved on Pass 2 with revealed pattern A____
				{Word: "2D", Guess: "WRONG"},
				{Word: "4D", Guess: ""},
				{Word: "5D", Guess: ""}, // 3rd miss in a row for sports_fan -> stop!
			}},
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

	// Verify strict blindness on Pass 1 payload.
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

	// Verify crossing letter reveal on Pass 2: 3A must show A____ after 1D ("TRAILER").
	found3A := false
	for _, c := range rec.inputs[1].Unsolved {
		if c.ID == "3A" {
			found3A = true
			if c.Pattern != "A____" {
				t.Fatalf("expected 3A pattern A____ on Pass 2, got %q", c.Pattern)
			}
		}
	}
	if !found3A {
		t.Fatal("expected 3A to still be unsolved entering Pass 2")
	}
}

func TestPlayAllValidatesAgainstSchema(t *testing.T) {
	p, b := samplePuzzleAndNews(t)
	// Empty responses on both passes: remaining clues become "" misses on Pass 2 until limit (3, 4, 6).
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
