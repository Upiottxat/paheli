package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"paheli/internal/creator"
	"paheli/internal/news"
	"paheli/internal/policy"
	"paheli/internal/reflector"
	"paheli/internal/schema"
)

// Creator abstracts puzzle creation for live runs and unit tests.
type Creator interface {
	Create(ctx context.Context, puzzleID string, bundle news.DayBundle, brief creator.Brief) (schema.Puzzle, error)
}

// Player abstracts 3-persona puzzle solving for live runs and unit tests.
type Player interface {
	PlayAll(ctx context.Context, puzzle schema.Puzzle, bundle news.DayBundle) ([]schema.Play, error)
}

// Reflector abstracts post-round policy reflection for live runs and unit tests.
type Reflector interface {
	Reflect(ctx context.Context, current policy.CreatorPolicy, history []reflector.RoundSummary, tel reflector.Telemetry) (reflector.Result, error)
}

// NewsLoader returns a DayBundle for a given date.
type NewsLoader func(ctx context.Context, date string) (news.DayBundle, error)

// Engine orchestrates multi-round self-improvement training, final runs, and ablation comparisons.
type Engine struct {
	Creator   Creator
	Player    Player
	Reflector Reflector
	LoadNews  NewsLoader
}

// RoundLog is one entry written to improvement_log.json.
type RoundLog struct {
	Round       int                  `json:"round"`
	PuzzleID    string               `json:"puzzle_id"`
	NewsDate    string               `json:"news_date"`
	Scores      map[string]int       `json:"scores"`
	GaveUp      map[string]bool      `json:"gave_up"`
	Loss        int                  `json:"loss"`
	Diagnosis   string               `json:"diagnosis"`
	Changes     []policy.FieldChange `json:"changes"`
	PolicyAfter string               `json:"policy_after"`
	Telemetry   reflector.Telemetry  `json:"telemetry"`
}

// ImprovementLog is the top-level artifact written at the end of training.
type ImprovementLog struct {
	Rounds []RoundLog `json:"rounds"`
}

// AblationDay compares baseline v0 vs learned policy on the same unseen day.
type AblationDay struct {
	NewsDate string         `json:"news_date"`
	V0Scores map[string]int `json:"v0_scores"`
	V0Loss   int            `json:"v0_loss"`
	V0GaveUp int            `json:"v0_gave_up"`
	V5Scores map[string]int `json:"v5_scores"`
	V5Loss   int            `json:"v5_loss"`
	V5GaveUp int            `json:"v5_gave_up"`
}

// AblationReport summarizes v0 vs final policy performance across unseen days.
type AblationReport struct {
	Days      []AblationDay `json:"days"`
	V0AvgLoss float64       `json:"v0_avg_loss"`
	V5AvgLoss float64       `json:"v5_avg_loss"`
	V0GaveUp  int           `json:"v0_total_gave_up"`
	V5GaveUp  int           `json:"v5_total_gave_up"`
	Improved  bool          `json:"improved"`
}

// Train runs the self-improvement loop across dates, saving round puzzles, policy snapshots,
// improvement_log.json, and improvement_log.md.
func (e *Engine) Train(ctx context.Context, dates []string, outDir string) (ImprovementLog, policy.CreatorPolicy, error) {
	if len(dates) == 0 {
		return ImprovementLog{}, policy.CreatorPolicy{}, fmt.Errorf("runner: at least one training date is required")
	}

	policiesDir := filepath.Join(outDir, "policies")
	cur := policy.DefaultV0()
	if err := policy.Save(filepath.Join(policiesDir, "policy_v0.json"), cur); err != nil {
		return ImprovementLog{}, policy.CreatorPolicy{}, err
	}

	var log ImprovementLog
	var history []reflector.RoundSummary

	for i, date := range dates {
		roundNum := i + 1
		puzzleID := fmt.Sprintf("round-%d", roundNum)

		bundle, err := e.LoadNews(ctx, date)
		if err != nil {
			return log, cur, fmt.Errorf("round %d news (%s): %w", roundNum, date, err)
		}

		puz, err := e.playRound(ctx, puzzleID, bundle, cur)
		if err != nil {
			return log, cur, fmt.Errorf("round %d: %w", roundNum, err)
		}
		if err := schema.SavePuzzle(filepath.Join(outDir, puzzleID+".json"), puz); err != nil {
			return log, cur, err
		}

		tel := reflector.ComputeTelemetry(puz)
		res, err := e.Reflector.Reflect(ctx, cur, history, tel)
		if err != nil {
			return log, cur, fmt.Errorf("round %d reflect: %w", roundNum, err)
		}

		nextPath := filepath.Join(policiesDir, fmt.Sprintf("policy_v%d.json", res.NextPolicy.Version))
		if err := policy.Save(nextPath, res.NextPolicy); err != nil {
			return log, cur, err
		}

		scores := map[string]int{}
		gaveUp := map[string]bool{}
		for _, pl := range puz.Plays {
			scores[pl.Persona] = pl.WordsSolved
			gaveUp[pl.Persona] = pl.GaveUp
		}

		log.Rounds = append(log.Rounds, RoundLog{
			Round:       roundNum,
			PuzzleID:    puzzleID,
			NewsDate:    date,
			Scores:      scores,
			GaveUp:      gaveUp,
			Loss:        tel.Loss,
			Diagnosis:   res.Diagnosis,
			Changes:     res.Changes,
			PolicyAfter: filepath.ToSlash(nextPath),
			Telemetry:   tel,
		})
		history = append(history, reflector.RoundSummary{
			Round:       roundNum,
			NewsDate:    date,
			Scores:      scores,
			Loss:        tel.Loss,
			GaveUpCount: tel.GaveUpCount,
			Diagnosis:   res.Diagnosis,
		})
		cur = res.NextPolicy
	}

	if err := writeJSON(filepath.Join(outDir, "improvement_log.json"), log); err != nil {
		return log, cur, err
	}
	if err := os.WriteFile(filepath.Join(outDir, "improvement_log.md"), []byte(renderMarkdown(log)), 0o644); err != nil {
		return log, cur, err
	}
	return log, cur, nil
}

// Final runs a frozen policy on unseen dates and writes final-1.json .. final-N.json.
func (e *Engine) Final(ctx context.Context, pol policy.CreatorPolicy, dates []string, outDir string) ([]schema.Puzzle, error) {
	if len(dates) == 0 {
		return nil, fmt.Errorf("runner: at least one final date is required")
	}
	puzzles := make([]schema.Puzzle, 0, len(dates))
	for i, date := range dates {
		puzzleID := fmt.Sprintf("final-%d", i+1)
		bundle, err := e.LoadNews(ctx, date)
		if err != nil {
			return nil, fmt.Errorf("%s news (%s): %w", puzzleID, date, err)
		}
		puz, err := e.playRound(ctx, puzzleID, bundle, pol)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", puzzleID, err)
		}
		if err := schema.SavePuzzle(filepath.Join(outDir, puzzleID+".json"), puz); err != nil {
			return nil, err
		}
		puzzles = append(puzzles, puz)
	}
	return puzzles, nil
}

// Ablation evaluates baseline v0 and learned v5 on the same unseen dates.
func (e *Engine) Ablation(ctx context.Context, v0, v5 policy.CreatorPolicy, dates []string, outPath string) (AblationReport, error) {
	var rep AblationReport
	if len(dates) == 0 {
		return rep, fmt.Errorf("runner: at least one ablation date is required")
	}
	var v0LossSum, v5LossSum int
	for i, date := range dates {
		bundle, err := e.LoadNews(ctx, date)
		if err != nil {
			return rep, fmt.Errorf("ablation news (%s): %w", date, err)
		}
		p0, err := e.playRound(ctx, fmt.Sprintf("ablation-v0-%d", i+1), bundle, v0)
		if err != nil {
			return rep, err
		}
		p5, err := e.playRound(ctx, fmt.Sprintf("ablation-v5-%d", i+1), bundle, v5)
		if err != nil {
			return rep, err
		}
		t0 := reflector.ComputeTelemetry(p0)
		t5 := reflector.ComputeTelemetry(p5)
		v0LossSum += t0.Loss
		v5LossSum += t5.Loss
		rep.V0GaveUp += t0.GaveUpCount
		rep.V5GaveUp += t5.GaveUpCount
		rep.Days = append(rep.Days, AblationDay{
			NewsDate: date,
			V0Scores: scoreMap(p0.Plays),
			V0Loss:   t0.Loss,
			V0GaveUp: t0.GaveUpCount,
			V5Scores: scoreMap(p5.Plays),
			V5Loss:   t5.Loss,
			V5GaveUp: t5.GaveUpCount,
		})
	}
	n := float64(len(dates))
	rep.V0AvgLoss = float64(v0LossSum) / n
	rep.V5AvgLoss = float64(v5LossSum) / n
	rep.Improved = rep.V5AvgLoss < rep.V0AvgLoss || (rep.V5AvgLoss == rep.V0AvgLoss && rep.V5GaveUp < rep.V0GaveUp)
	if outPath != "" {
		if err := writeJSON(outPath, rep); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

func (e *Engine) playRound(ctx context.Context, puzzleID string, bundle news.DayBundle, pol policy.CreatorPolicy) (schema.Puzzle, error) {
	fmt.Fprintf(os.Stderr, "[%s %s] creating puzzle (v%d)...\n", puzzleID, bundle.Date, pol.Version)
	puz, err := e.Creator.Create(ctx, puzzleID, bundle, pol.ToBrief())
	if err != nil {
		return schema.Puzzle{}, err
	}
	fmt.Fprintf(os.Stderr, "[%s %s] playing 3 personas...\n", puzzleID, bundle.Date)
	plays, err := e.Player.PlayAll(ctx, puz, bundle)
	if err != nil {
		return schema.Puzzle{}, err
	}
	puz.Plays = plays
	if errs := schema.Validate(puz); len(errs) > 0 {
		return schema.Puzzle{}, fmt.Errorf("validation failed: %s", strings.Join(errs, "; "))
	}
	scores := scoreMap(plays)
	fmt.Fprintf(os.Stderr, "[%s %s] done: sports=%d ent=%d ca=%d\n", puzzleID, bundle.Date, scores["sports_fan"], scores["entertainment_fan"], scores["current_affairs_fan"])
	return puz, nil
}

func scoreMap(plays []schema.Play) map[string]int {
	m := make(map[string]int, len(plays))
	for _, pl := range plays {
		m[pl.Persona] = pl.WordsSolved
	}
	return m
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

func renderMarkdown(log ImprovementLog) string {
	var sb strings.Builder
	sb.WriteString("# Improvement Log\n\n")
	sb.WriteString("| Round | Date | Sports | Entertainment | Current Affairs | Loss | Gave Up | Changes |\n")
	sb.WriteString("|---:|---|---:|---:|---:|---:|---:|---|\n")
	for _, r := range log.Rounds {
		var ch []string
		for _, c := range r.Changes {
			ch = append(ch, fmt.Sprintf("%s: %s → %s", c.Field, c.Old, c.New))
		}
		changeText := strings.Join(ch, "; ")
		if changeText == "" {
			changeText = "(none)"
		}
		gaveUpCount := 0
		for _, g := range r.GaveUp {
			if g {
				gaveUpCount++
			}
		}
		sb.WriteString(fmt.Sprintf("| %d | %s | %d/8 | %d/8 | %d/8 | %d | %d | %s |\n",
			r.Round, r.NewsDate,
			r.Scores["sports_fan"], r.Scores["entertainment_fan"], r.Scores["current_affairs_fan"],
			r.Loss, gaveUpCount, changeText,
		))
	}
	sb.WriteString("\n## Diagnoses\n")
	for _, r := range log.Rounds {
		sb.WriteString(fmt.Sprintf("\n### Round %d (%s)\n%s\n", r.Round, r.NewsDate, r.Diagnosis))
	}
	return sb.String()
}
