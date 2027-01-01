package reflector

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"paheli/internal/llm"
	"paheli/internal/policy"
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

func TestReflectProducesBoundedUpdatedPolicy(t *testing.T) {
	fake := &fakeLLM{
		resp: `{
			"diagnosis": "sports_fan gave up after 3 misses due to body-only clues",
			"patch": {
				"topic_targets": {"sports": 3, "entertainment": 3, "current_affairs": 2, "other": 0},
				"target_headline_share": 0.65,
				"clue_difficulty": "easy",
				"clue_rules": ["Prefer concrete headline hooks"],
				"candidate_rules": ["Avoid obscure surnames"],
				"rationale": "Raise headline solvability and remove unaligned other words"
			}
		}`,
	}

	agent := New(fake, "gpt-test")
	res, err := agent.Reflect(
		context.Background(),
		policy.DefaultV0(),
		[]RoundSummary{{Round: 1, NewsDate: "2026-12-25", Scores: map[string]int{"sports_fan": 3}, Loss: 2}},
		Telemetry{PuzzleID: "round-1", NewsDate: "2026-12-25", Loss: 2, GaveUpCount: 1},
	)
	if err != nil {
		t.Fatalf("Reflect failed: %v", err)
	}
	if res.NextPolicy.Version != 1 || res.NextPolicy.ClueDifficulty != "easy" {
		t.Fatalf("unexpected updated policy: %+v", res.NextPolicy)
	}
	if res.Diagnosis == "" || len(res.Changes) == 0 {
		t.Fatalf("expected diagnosis and changes, got %+v", res)
	}
}

func TestReflectErrorPropagation(t *testing.T) {
	agent := New(&fakeLLM{err: errors.New("api down")}, "gpt-test")
	if _, err := agent.Reflect(context.Background(), policy.DefaultV0(), nil, Telemetry{}); err == nil {
		t.Fatal("expected error when LLM fails")
	}
}
