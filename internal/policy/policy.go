package policy

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"paheli/internal/creator"
	"paheli/internal/schema"
)

const (
	maxRules       = 8
	minShare       = 0.15
	maxShare       = 0.95
	maxShareDelta  = 0.20
	topicOrderSize = 4
)

var topicOrder = [topicOrderSize]string{"sports", "entertainment", "current_affairs", "other"}

// CreatorPolicy holds the creator agent's explicit, versioned learning state.
type CreatorPolicy struct {
	Version             int            `json:"version"`
	TopicTargets        map[string]int `json:"topic_targets"`
	TargetHeadlineShare float64        `json:"target_headline_share"`
	MinWordLength       int            `json:"min_word_length"`
	MaxWordLength       int            `json:"max_word_length"`
	ClueDifficulty      string         `json:"clue_difficulty"` // easy | medium | hard
	ClueRules           []string       `json:"clue_rules"`
	CandidateRules      []string       `json:"candidate_rules"`
	Rationale           string         `json:"rationale"`
}

// Patch is the structured update proposed by the reflector after a round.
type Patch struct {
	TopicTargets        map[string]int `json:"topic_targets"`
	TargetHeadlineShare *float64       `json:"target_headline_share,omitempty"`
	MinWordLength       *int           `json:"min_word_length,omitempty"`
	MaxWordLength       *int           `json:"max_word_length,omitempty"`
	ClueDifficulty      string         `json:"clue_difficulty,omitempty"`
	ClueRules           []string       `json:"clue_rules,omitempty"`
	CandidateRules      []string       `json:"candidate_rules,omitempty"`
	Rationale           string         `json:"rationale"`
}

// FieldChange records a single bounded diff between consecutive policy versions.
type FieldChange struct {
	Field string `json:"field"`
	Old   string `json:"old"`
	New   string `json:"new"`
}

// DefaultV0 returns the deliberately naive baseline policy used in Round 1.
func DefaultV0() CreatorPolicy {
	return CreatorPolicy{
		Version: 0,
		TopicTargets: map[string]int{
			"sports":          2,
			"entertainment":   2,
			"current_affairs": 2,
			"other":           2,
		},
		TargetHeadlineShare: 0.50,
		MinWordLength:       3,
		MaxWordLength:       8,
		ClueDifficulty:      "medium",
		ClueRules:           []string{"Write concise, clear clues tied to that day's news."},
		CandidateRules:      []string{"Choose concrete nouns or verbs central to the article."},
		Rationale:           "Naive balanced baseline before observing any player feedback.",
	}
}

// ToBrief converts the policy into the prompt brief consumed by creator.Agent.
func (p CreatorPolicy) ToBrief() creator.Brief {
	topics := make(map[string]int, len(p.TopicTargets))
	for k, v := range p.TopicTargets {
		topics[k] = v
	}
	return creator.Brief{
		TopicTargets:        topics,
		TargetHeadlineShare: p.TargetHeadlineShare,
		MinWordLength:       p.MinWordLength,
		MaxWordLength:       p.MaxWordLength,
		ClueDifficulty:      p.ClueDifficulty,
		ClueRules:           append([]string(nil), p.ClueRules...),
		CandidateRules:      append([]string(nil), p.CandidateRules...),
	}
}

// ApplyPatch applies bounded guardrails to patch, bumps Version, and returns the diff.
func (p CreatorPolicy) ApplyPatch(patch Patch) (CreatorPolicy, []FieldChange) {
	next := p
	next.Version = p.Version + 1
	next.TopicTargets = cloneTopics(p.TopicTargets)
	next.ClueRules = append([]string(nil), p.ClueRules...)
	next.CandidateRules = append([]string(nil), p.CandidateRules...)
	if strings.TrimSpace(patch.Rationale) != "" {
		next.Rationale = strings.TrimSpace(patch.Rationale)
	}

	var changes []FieldChange

	// 1. Topic targets: clamp each delta to +/-1 and normalize sum to exactly 8.
	if len(patch.TopicTargets) > 0 {
		proposed := cloneTopics(p.TopicTargets)
		for _, t := range topicOrder {
			if want, ok := patch.TopicTargets[t]; ok {
				cur := p.TopicTargets[t]
				delta := clampInt(want-cur, -1, 1)
				val := cur + delta
				if val < 0 {
					val = 0
				}
				proposed[t] = val
			}
		}
		normalizeTopicsToEight(proposed)
		for _, t := range topicOrder {
			if proposed[t] != p.TopicTargets[t] {
				changes = append(changes, FieldChange{
					Field: "topic_targets." + t,
					Old:   fmt.Sprintf("%d", p.TopicTargets[t]),
					New:   fmt.Sprintf("%d", proposed[t]),
				})
			}
		}
		next.TopicTargets = proposed
	}

	// 2. Headline-solvable share: clamp delta to +/-0.20 within [0.15, 0.95].
	if patch.TargetHeadlineShare != nil {
		delta := clampFloat(*patch.TargetHeadlineShare-p.TargetHeadlineShare, -maxShareDelta, maxShareDelta)
		val := clampFloat(p.TargetHeadlineShare+delta, minShare, maxShare)
		val = math.Round(val*100) / 100
		if val != p.TargetHeadlineShare {
			changes = append(changes, FieldChange{
				Field: "target_headline_share",
				Old:   fmt.Sprintf("%.2f", p.TargetHeadlineShare),
				New:   fmt.Sprintf("%.2f", val),
			})
		}
		next.TargetHeadlineShare = val
	}

	// 3. Word length bounds: keep within [3, 9] and Min <= Max.
	if patch.MinWordLength != nil {
		val := clampInt(*patch.MinWordLength, 3, schema.GridSize)
		if val != p.MinWordLength {
			changes = append(changes, FieldChange{
				Field: "min_word_length",
				Old:   fmt.Sprintf("%d", p.MinWordLength),
				New:   fmt.Sprintf("%d", val),
			})
		}
		next.MinWordLength = val
	}
	if patch.MaxWordLength != nil {
		val := clampInt(*patch.MaxWordLength, 3, schema.GridSize)
		if val != p.MaxWordLength {
			changes = append(changes, FieldChange{
				Field: "max_word_length",
				Old:   fmt.Sprintf("%d", p.MaxWordLength),
				New:   fmt.Sprintf("%d", val),
			})
		}
		next.MaxWordLength = val
	}
	if next.MinWordLength > next.MaxWordLength {
		next.MinWordLength = next.MaxWordLength
	}

	// 4. Clue difficulty.
	diff := strings.ToLower(strings.TrimSpace(patch.ClueDifficulty))
	if diff == "easy" || diff == "medium" || diff == "hard" {
		if diff != p.ClueDifficulty {
			changes = append(changes, FieldChange{
				Field: "clue_difficulty",
				Old:   p.ClueDifficulty,
				New:   diff,
			})
		}
		next.ClueDifficulty = diff
	}

	// 5. Rules lists (capped at maxRules concise items).
	if len(patch.ClueRules) > 0 {
		cleaned := cleanRules(patch.ClueRules)
		if strings.Join(cleaned, "|") != strings.Join(p.ClueRules, "|") {
			changes = append(changes, FieldChange{
				Field: "clue_rules",
				Old:   fmt.Sprintf("%d rules", len(p.ClueRules)),
				New:   fmt.Sprintf("%d rules", len(cleaned)),
			})
		}
		next.ClueRules = cleaned
	}
	if len(patch.CandidateRules) > 0 {
		cleaned := cleanRules(patch.CandidateRules)
		if strings.Join(cleaned, "|") != strings.Join(p.CandidateRules, "|") {
			changes = append(changes, FieldChange{
				Field: "candidate_rules",
				Old:   fmt.Sprintf("%d rules", len(p.CandidateRules)),
				New:   fmt.Sprintf("%d rules", len(cleaned)),
			})
		}
		next.CandidateRules = cleaned
	}

	return next, changes
}

// Save writes a policy snapshot to disk as indented JSON.
func Save(path string, p CreatorPolicy) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("policy: mkdir %q: %w", filepath.Dir(path), err)
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("policy: encode: %w", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("policy: write %q: %w", path, err)
	}
	return nil
}

// Load reads a policy snapshot from disk.
func Load(path string) (CreatorPolicy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return CreatorPolicy{}, fmt.Errorf("policy: read %q: %w", path, err)
	}
	var p CreatorPolicy
	if err := json.Unmarshal(data, &p); err != nil {
		return CreatorPolicy{}, fmt.Errorf("policy: decode %q: %w", path, err)
	}
	return p, nil
}

func cloneTopics(src map[string]int) map[string]int {
	dst := make(map[string]int, topicOrderSize)
	for _, t := range topicOrder {
		dst[t] = src[t]
	}
	return dst
}

func normalizeTopicsToEight(m map[string]int) {
	sum := func() int {
		s := 0
		for _, t := range topicOrder {
			s += m[t]
		}
		return s
	}
	for sum() < schema.WordCount {
		for _, t := range topicOrder[:3] {
			if sum() >= schema.WordCount {
				break
			}
			m[t]++
		}
	}
	for sum() > schema.WordCount {
		// Trim from "other" first, then major topics with highest counts.
		for _, t := range []string{"other", "sports", "entertainment", "current_affairs"} {
			if sum() <= schema.WordCount {
				break
			}
			if m[t] > 0 {
				m[t]--
			}
		}
	}
}

func cleanRules(raw []string) []string {
	var out []string
	for _, r := range raw {
		s := strings.TrimSpace(r)
		if s == "" {
			continue
		}
		out = append(out, s)
		if len(out) >= maxRules {
			break
		}
	}
	return out
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
