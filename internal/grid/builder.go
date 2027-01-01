package grid

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"paheli/internal/schema"
)

const (
	dirAcross = "across"
	dirDown   = "down"
)

// Candidate is a news-backed word ready to be placed into a 9x9 crossword grid.
type Candidate struct {
	Answer     string
	Clue       string
	Topic      string
	Source     schema.Source
	InHeadline bool
}

// Options controls scoring preferences for the backtracking grid builder.
type Options struct {
	TargetTopics        map[string]int
	TargetHeadlineShare float64
	MaxSolutions        int
	TimeBudget          time.Duration
}

type placement struct {
	cand Candidate
	row  int // 0-indexed
	col  int // 0-indexed
	dir  string
}

type boardState struct {
	cells  [schema.GridSize][schema.GridSize]byte
	across [schema.GridSize][schema.GridSize]bool
	down   [schema.GridSize][schema.GridSize]bool
}

func newBoardState() boardState {
	var b boardState
	for r := 0; r < schema.GridSize; r++ {
		for c := 0; c < schema.GridSize; c++ {
			b.cells[r][c] = '#'
		}
	}
	return b
}

// Build constructs a valid, 4-connected 9x9 crossword containing exactly 8 words.
// Every returned grid uses standard crossword numbering (1D, 3A, ...).
func Build(puzzleID, newsDate string, candidates []Candidate, opts Options) ([]string, []schema.Word, error) {
	if len(candidates) < schema.WordCount {
		return nil, nil, fmt.Errorf("grid: need at least %d candidates, got %d", schema.WordCount, len(candidates))
	}
	if opts.MaxSolutions <= 0 {
		opts.MaxSolutions = 60
	}
	if opts.TimeBudget <= 0 {
		opts.TimeBudget = 2 * time.Second
	}

	// Sort deterministically: longer words with balanced topics first for reliable placement.
	pool := make([]Candidate, len(candidates))
	copy(pool, candidates)
	sort.SliceStable(pool, func(i, j int) bool {
		if len(pool[i].Answer) != len(pool[j].Answer) {
			return len(pool[i].Answer) > len(pool[j].Answer)
		}
		return pool[i].Answer < pool[j].Answer
	})

	deadline := time.Now().Add(opts.TimeBudget)
	var bestPlacements []placement
	bestScore := math.Inf(-1)
	solutions := 0
	used := make([]bool, len(pool))
	current := make([]placement, 0, schema.WordCount)

	var search func(b *boardState)
	search = func(b *boardState) {
		if solutions >= opts.MaxSolutions || time.Now().After(deadline) {
			return
		}
		if len(current) == schema.WordCount {
			solutions++
			sc := scoreSolution(b, current, opts)
			if sc > bestScore {
				bestScore = sc
				bestPlacements = make([]placement, len(current))
				copy(bestPlacements, current)
			}
			return
		}

		for i, cand := range pool {
			if used[i] {
				continue
			}
			if len(current) == 0 {
				// Anchor first word near the center to leave room in all directions.
				row := schema.GridSize / 2
				col := (schema.GridSize - len(cand.Answer)) / 2
				p := placement{cand: cand, row: row, col: col, dir: dirAcross}
				if canPlace(b, p, false) {
					next := *b
					applyPlace(&next, p)
					used[i] = true
					current = append(current, p)
					search(&next)
					current = current[:len(current)-1]
					used[i] = false
				}
				continue
			}

			for _, p := range candidatePlacements(b, cand) {
				if solutions >= opts.MaxSolutions || time.Now().After(deadline) {
					return
				}
				next := *b
				applyPlace(&next, p)
				used[i] = true
				current = append(current, p)
				search(&next)
				current = current[:len(current)-1]
				used[i] = false
			}
		}
	}

	b := newBoardState()
	search(&b)

	if len(bestPlacements) != schema.WordCount {
		return nil, nil, errors.New("grid: could not find a valid 8-word connected layout")
	}

	finalBoard := newBoardState()
	for _, p := range bestPlacements {
		applyPlace(&finalBoard, p)
	}
	gridRows := renderGrid(&finalBoard)
	words := numberWords(gridRows, bestPlacements)
	return gridRows, words, nil
}

func candidatePlacements(b *boardState, cand Candidate) []placement {
	var out []placement
	wlen := len(cand.Answer)
	for r := 0; r < schema.GridSize; r++ {
		for c := 0; c < schema.GridSize; c++ {
			if c+wlen <= schema.GridSize {
				p := placement{cand: cand, row: r, col: c, dir: dirAcross}
				if canPlace(b, p, true) {
					out = append(out, p)
				}
			}
			if r+wlen <= schema.GridSize {
				p := placement{cand: cand, row: r, col: c, dir: dirDown}
				if canPlace(b, p, true) {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

func cellAt(b *boardState, r, c int) byte {
	if r < 0 || r >= schema.GridSize || c < 0 || c >= schema.GridSize {
		return '#'
	}
	return b.cells[r][c]
}

// canPlace enforces bounds, clean start/end borders, perpendicular-only crossings,
// and no side-by-side unintended parallel runs.
func canPlace(b *boardState, p placement, requireCrossing bool) bool {
	dr, dc := 0, 1
	pr, pc := 1, 0
	if p.dir == dirDown {
		dr, dc = 1, 0
		pr, pc = 0, 1
	}

	wlen := len(p.cand.Answer)
	endR := p.row + dr*(wlen-1)
	endC := p.col + dc*(wlen-1)
	if p.row < 0 || p.col < 0 || endR >= schema.GridSize || endC >= schema.GridSize {
		return false
	}

	// Cells immediately before start and after end must be empty.
	if cellAt(b, p.row-dr, p.col-dc) != '#' || cellAt(b, endR+dr, endC+dc) != '#' {
		return false
	}

	crossings := 0
	for i := 0; i < wlen; i++ {
		r := p.row + dr*i
		c := p.col + dc*i
		ch := p.cand.Answer[i]
		existing := b.cells[r][c]
		if existing == '#' {
			// Empty cell must not touch occupied cells perpendicularly (prevents 2+ letter side runs).
			if cellAt(b, r-pr, c-pc) != '#' || cellAt(b, r+pr, c+pc) != '#' {
				return false
			}
			continue
		}
		if existing != ch {
			return false
		}
		// Must cross a perpendicular word only, never overlap along the same direction.
		if p.dir == dirAcross && b.across[r][c] {
			return false
		}
		if p.dir == dirDown && b.down[r][c] {
			return false
		}
		crossings++
	}
	if requireCrossing && crossings == 0 {
		return false
	}
	return true
}

func applyPlace(b *boardState, p placement) {
	dr, dc := 0, 1
	if p.dir == dirDown {
		dr, dc = 1, 0
	}
	for i := 0; i < len(p.cand.Answer); i++ {
		r := p.row + dr*i
		c := p.col + dc*i
		b.cells[r][c] = p.cand.Answer[i]
		if p.dir == dirAcross {
			b.across[r][c] = true
		} else {
			b.down[r][c] = true
		}
	}
}

func scoreSolution(b *boardState, placed []placement, opts Options) float64 {
	score := 0.0

	// Reward crossings so clues actually help each other.
	crossings := 0
	for r := 0; r < schema.GridSize; r++ {
		for c := 0; c < schema.GridSize; c++ {
			if b.across[r][c] && b.down[r][c] {
				crossings++
			}
		}
	}
	score += float64(crossings) * 2.0

	// Match target topic distribution if provided.
	if len(opts.TargetTopics) > 0 {
		got := map[string]int{}
		for _, p := range placed {
			got[p.cand.Topic]++
		}
		for topic, want := range opts.TargetTopics {
			diff := got[topic] - want
			if diff < 0 {
				diff = -diff
			}
			score -= float64(diff) * 5.0
		}
	}

	// Match target headline-solvable ratio.
	headlineCount := 0
	for _, p := range placed {
		if p.cand.InHeadline {
			headlineCount++
		}
	}
	share := float64(headlineCount) / float64(len(placed))
	score -= math.Abs(share-opts.TargetHeadlineShare) * 6.0

	return score
}

func renderGrid(b *boardState) []string {
	rows := make([]string, schema.GridSize)
	for r := 0; r < schema.GridSize; r++ {
		rows[r] = string(b.cells[r][:])
	}
	return rows
}

func numberWords(gridRows []string, placed []placement) []schema.Word {
	byStart := map[string]placement{}
	for _, p := range placed {
		key := fmt.Sprintf("%s:%d:%d", p.dir, p.row+1, p.col+1)
		byStart[key] = p
	}

	at := func(r, c int) byte {
		if r < 0 || r >= schema.GridSize || c < 0 || c >= schema.GridSize {
			return '#'
		}
		return gridRows[r][c]
	}

	var words []schema.Word
	n := 0
	for r := 0; r < schema.GridSize; r++ {
		for c := 0; c < schema.GridSize; c++ {
			if at(r, c) == '#' {
				continue
			}
			startsAcross := at(r, c-1) == '#' && at(r, c+1) != '#'
			startsDown := at(r-1, c) == '#' && at(r+1, c) != '#'
			if !startsAcross && !startsDown {
				continue
			}
			n++
			if startsAcross {
				p := byStart[fmt.Sprintf("%s:%d:%d", dirAcross, r+1, c+1)]
				words = append(words, schema.Word{
					ID:        fmt.Sprintf("%dA", n),
					Direction: dirAcross,
					Row:       r + 1,
					Col:       c + 1,
					Answer:    strings.ToUpper(p.cand.Answer),
					Clue:      p.cand.Clue,
					Topic:     p.cand.Topic,
					Source:    p.cand.Source,
				})
			}
			if startsDown {
				p := byStart[fmt.Sprintf("%s:%d:%d", dirDown, r+1, c+1)]
				words = append(words, schema.Word{
					ID:        fmt.Sprintf("%dD", n),
					Direction: dirDown,
					Row:       r + 1,
					Col:       c + 1,
					Answer:    strings.ToUpper(p.cand.Answer),
					Clue:      p.cand.Clue,
					Topic:     p.cand.Topic,
					Source:    p.cand.Source,
				})
			}
		}
	}
	return words
}
