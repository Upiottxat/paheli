package creator

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"paheli/internal/llm"
	"paheli/internal/news"
	"paheli/internal/schema"
)

type fakeLLM struct {
	resp string
	err  error
}

func (f *fakeLLM) ChatJSON(_ context.Context, _ llm.Request, out any) error {
	if f.err != nil {
		return f.err
	}
	return json.Unmarshal([]byte(f.resp), out)
}

func testBundle() news.DayBundle {
	return news.DayBundle{
		Date:     "2026-12-30",
		Provider: "guardian",
		Articles: []news.Article{
			{ID: "a1", Title: "Trailer breaks record", URL: "https://example.com/1", PublishedDate: "2026-12-30", Topic: "entertainment", Body: "Two-minute preview"},
			{ID: "a2", Title: "Wicket seals win", URL: "https://example.com/2", PublishedDate: "2026-12-30", Topic: "sports", Body: "Last ball drama"},
			{ID: "a3", Title: "City budget passed", URL: "https://example.com/3", PublishedDate: "2026-12-30", Topic: "current_affairs", Body: "Spending plan"},
		},
	}
}

func TestCreateBuildsValidPuzzleAndFiltersBadCandidates(t *testing.T) {
	fake := &fakeLLM{
		resp: `{"candidates":[
			{"answer":"TRAILER","clue":"Two-minute preview","topic":"entertainment","article_id":"a1"},
			{"answer":"TRAILER","clue":"Duplicate entry","topic":"entertainment","article_id":"a1"},
			{"answer":"WICKET","clue":"It fell on the final ball","topic":"sports","article_id":"a2"},
			{"answer":"BAD1","clue":"Digits should be rejected","topic":"sports","article_id":"a2"},
			{"answer":"ALBUM","clue":"Surprise midnight album","topic":"entertainment","article_id":"a1"},
			{"answer":"ALBUM","clue":"Surprise midnight record","topic":"entertainment","article_id":"a1"},
			{"answer":"BUDGET","clue":"Annual spending plan","topic":"current_affairs","article_id":"a3"},
			{"answer":"MEDAL","clue":"Prize for teenage sprinter","topic":"sports","article_id":"a2"},
			{"answer":"MERGER","clue":"Two airlines become one","topic":"current_affairs","article_id":"a3"},
			{"answer":"ACTOR","clue":"Performer turning director","topic":"entertainment","article_id":"a1"},
			{"answer":"SINGER","clue":"Added five tour dates","topic":"entertainment","article_id":"a1"},
			{"answer":"SUMMIT","clue":"Leaders met in Geneva","topic":"invalid_topic","article_id":"a3"},
			{"answer":"GHOST","clue":"Unknown article id","topic":"sports","article_id":"missing"}
		]}`,
	}

	agent := New(fake, "gpt-test")
	puzzle, err := agent.Create(context.Background(), "round-1", testBundle(), Brief{
		TopicTargets:        map[string]int{"sports": 3, "entertainment": 3, "current_affairs": 2},
		TargetHeadlineShare: 0.5,
		ClueDifficulty:      "medium",
		ClueRules:           []string{"Keep clues concise"},
		CandidateRules:      []string{"Avoid obscure acronyms"},
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if len(puzzle.Words) != schema.WordCount || len(puzzle.Grid) != schema.GridSize {
		t.Fatalf("unexpected puzzle shape: grid=%d words=%d", len(puzzle.Grid), len(puzzle.Words))
	}

	// Attach dummy plays to verify full schema validation.
	puzzle.Plays = []schema.Play{
		{Persona: "sports_fan", Attempts: []schema.Attempt{}},
		{Persona: "entertainment_fan", Attempts: []schema.Attempt{}},
		{Persona: "current_affairs_fan", Attempts: []schema.Attempt{}},
	}
	if errs := schema.Validate(puzzle); len(errs) != 0 {
		t.Fatalf("created puzzle failed schema.Validate: %v", errs)
	}
}

func TestCreateLLMFailure(t *testing.T) {
	agent := New(&fakeLLM{err: errors.New("boom")}, "gpt-test")
	if _, err := agent.Create(context.Background(), "r1", testBundle(), Brief{}); err == nil {
		t.Fatal("expected error when LLM fails")
	}
}
