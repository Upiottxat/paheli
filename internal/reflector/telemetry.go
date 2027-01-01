package reflector

import (
	"strings"

	"paheli/internal/news"
	"paheli/internal/schema"
)

// PersonaMetric summarizes how one persona played a puzzle relative to the [5, 6] target.
type PersonaMetric struct {
	Persona       string `json:"persona"`
	WordsSolved   int    `json:"words_solved"`
	TargetDelta   int    `json:"target_delta"` // <0 too hard, 0 in [5,6], >0 too easy
	GaveUp        bool   `json:"gave_up"`
	MaxMissStreak int    `json:"max_miss_streak"`
	Attempts      int    `json:"attempts"`
	EmptyGuesses  int    `json:"empty_guesses"`
}

// TopicMetric summarizes solve rates for words in a given topic.
type TopicMetric struct {
	Words           int     `json:"words"`
	InTopicRate     float64 `json:"in_topic_solve_rate"`
	OutOfTopicRate  float64 `json:"out_of_topic_solve_rate"`
	OverallSolvePct float64 `json:"overall_solve_pct"`
}

// Telemetry holds deterministic, objective diagnostics computed purely from play results.
type Telemetry struct {
	PuzzleID          string                 `json:"puzzle_id"`
	NewsDate          string                 `json:"news_date"`
	Loss              int                    `json:"loss"` // 0 means all 3 personas solved 5 or 6
	GaveUpCount       int                    `json:"gave_up_count"`
	Personas          []PersonaMetric        `json:"personas"`
	ByTopic           map[string]TopicMetric `json:"by_topic"`
	HeadlineSolveRate float64                `json:"headline_solve_rate"`
	BodyOnlySolveRate float64                `json:"body_only_solve_rate"`
	SolvedByWord      map[string][]string    `json:"solved_by_word"`
	WrongGuesses      map[string][]string    `json:"wrong_guesses,omitempty"`
}

// ComputeTelemetry calculates exact play diagnostics for a completed puzzle.
func ComputeTelemetry(p schema.Puzzle) Telemetry {
	wordsByID := make(map[string]schema.Word, len(p.Words))
	for _, w := range p.Words {
		wordsByID[w.ID] = w
	}

	solvedBy := make(map[string]map[string]bool, len(p.Words))
	wrong := map[string][]string{}
	for _, w := range p.Words {
		solvedBy[w.ID] = map[string]bool{}
	}

	t := Telemetry{
		PuzzleID:     p.PuzzleID,
		NewsDate:     p.NewsDate,
		ByTopic:      map[string]TopicMetric{},
		SolvedByWord: map[string][]string{},
		WrongGuesses: wrong,
	}

	for _, pl := range p.Plays {
		streak, maxStreak, emptyCount := 0, 0, 0
		for _, a := range pl.Attempts {
			w, ok := wordsByID[a.Word]
			if !ok {
				continue
			}
			if a.Guess == "" {
				emptyCount++
			}
			if a.Guess == w.Answer {
				solvedBy[a.Word][pl.Persona] = true
				streak = 0
			} else {
				streak++
				if streak > maxStreak {
					maxStreak = streak
				}
				if a.Guess != "" {
					wrong[a.Word] = append(wrong[a.Word], a.Guess)
				}
			}
		}

		delta := targetDelta(pl.WordsSolved)
		t.Loss += absInt(delta)
		if pl.GaveUp {
			t.GaveUpCount++
		}
		t.Personas = append(t.Personas, PersonaMetric{
			Persona:       pl.Persona,
			WordsSolved:   pl.WordsSolved,
			TargetDelta:   delta,
			GaveUp:        pl.GaveUp,
			MaxMissStreak: maxStreak,
			Attempts:      len(pl.Attempts),
			EmptyGuesses:  emptyCount,
		})
	}

	type accum struct{ words, inHit, inTot, outHit, outTot int }
	byTopic := map[string]*accum{}
	var headHit, headTot, bodyHit, bodyTot int

	for _, w := range p.Words {
		ac, ok := byTopic[w.Topic]
		if !ok {
			ac = &accum{}
			byTopic[w.Topic] = ac
		}
		ac.words++

		inHeadline := strings.Contains(strings.ToLower(w.Source.Title), strings.ToLower(w.Answer))
		var solvers []string
		for _, pl := range p.Plays {
			hit := solvedBy[w.ID][pl.Persona]
			if hit {
				solvers = append(solvers, pl.Persona)
			}
			if news.PersonaTopics[pl.Persona][w.Topic] {
				ac.inTot++
				if hit {
					ac.inHit++
				}
			} else {
				ac.outTot++
				if hit {
					ac.outHit++
				}
			}
			if inHeadline {
				headTot++
				if hit {
					headHit++
				}
			} else {
				bodyTot++
				if hit {
					bodyHit++
				}
			}
		}
		t.SolvedByWord[w.ID] = solvers
	}

	for topic, ac := range byTopic {
		t.ByTopic[topic] = TopicMetric{
			Words:           ac.words,
			InTopicRate:     ratio(ac.inHit, ac.inTot),
			OutOfTopicRate:  ratio(ac.outHit, ac.outTot),
			OverallSolvePct: ratio(ac.inHit+ac.outHit, ac.inTot+ac.outTot),
		}
	}
	t.HeadlineSolveRate = ratio(headHit, headTot)
	t.BodyOnlySolveRate = ratio(bodyHit, bodyTot)
	return t
}

func targetDelta(solved int) int {
	if solved < 5 {
		return solved - 5
	}
	if solved > 6 {
		return solved - 6
	}
	return 0
}

func ratio(hit, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(hit) / float64(total)
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
