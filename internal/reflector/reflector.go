package reflector

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"paheli/internal/llm"
	"paheli/internal/policy"
)

// JSONCaller is satisfied by *llm.Client and test fakes.
type JSONCaller interface {
	ChatJSON(ctx context.Context, req llm.Request, out any) error
}

// RoundSummary provides concise context from prior rounds so the reflector avoids oscillating.
type RoundSummary struct {
	Round       int            `json:"round"`
	NewsDate    string         `json:"news_date"`
	Scores      map[string]int `json:"scores"`
	Loss        int            `json:"loss"`
	GaveUpCount int            `json:"gave_up_count"`
	Diagnosis   string         `json:"diagnosis"`
}

// Result captures the updated policy and human-readable reasoning for one reflection step.
type Result struct {
	Diagnosis  string               `json:"diagnosis"`
	NextPolicy policy.CreatorPolicy `json:"next_policy"`
	Changes    []policy.FieldChange `json:"changes"`
}

type rawReflection struct {
	Diagnosis string       `json:"diagnosis"`
	Patch     policy.Patch `json:"patch"`
}

// Agent analyzes play telemetry and proposes bounded improvements to CreatorPolicy.
type Agent struct {
	llm   JSONCaller
	model string
}

// New creates a Reflector Agent backed by caller and model.
func New(caller JSONCaller, model string) *Agent {
	return &Agent{llm: caller, model: model}
}

// Reflect reads current policy, round history, and latest telemetry to emit the next policy version.
func (a *Agent) Reflect(ctx context.Context, current policy.CreatorPolicy, history []RoundSummary, tel Telemetry) (Result, error) {
	sysPrompt := "You are the self-improvement optimizer for a daily news crossword creator. " +
		"Goal: every persona (sports_fan limit 3, entertainment_fan limit 4, current_affairs_fan limit 6) solves 5 or 6 of 8 words (loss = 0) with minimal give-ups. " +
		"Propose small, evidence-based policy adjustments grounded strictly in the telemetry. Return strictly valid JSON."

	polJSON, _ := json.Marshal(current)
	histJSON, _ := json.Marshal(history)
	telJSON, _ := json.Marshal(tel)

	var sb strings.Builder
	sb.WriteString("Analyze the latest round and propose a PolicyPatch for the next round.\n")
	sb.WriteString("Current policy:\n")
	sb.Write(polJSON)
	sb.WriteString("\n\nPrior round history:\n")
	sb.Write(histJSON)
	sb.WriteString("\n\nLatest round telemetry:\n")
	sb.Write(telJSON)
	sb.WriteString("\n\nReturn JSON object:\n")
	sb.WriteString(`{"diagnosis":"concise root cause analysis","patch":{"topic_targets":{"sports":3,"entertainment":3,"current_affairs":2,"other":0},"target_headline_share":0.6,"min_word_length":3,"max_word_length":8,"clue_difficulty":"easy|medium|hard","clue_rules":["..."],"candidate_rules":["..."],"rationale":"why these changes improve balance"}}`)

	var raw rawReflection
	err := a.llm.ChatJSON(ctx, llm.Request{
		Role:        "reflector",
		Model:       a.model,
		System:      sysPrompt,
		User:        sb.String(),
		Temperature: 0.2,
		MaxTokens:   2048,
	}, &raw)
	if err != nil {
		return Result{}, fmt.Errorf("reflector: llm reflect: %w", err)
	}

	nextPolicy, changes := current.ApplyPatch(raw.Patch)
	return Result{
		Diagnosis:  strings.TrimSpace(raw.Diagnosis),
		NextPolicy: nextPolicy,
		Changes:    changes,
	}, nil
}
