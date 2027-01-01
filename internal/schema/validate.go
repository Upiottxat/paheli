package schema

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	gridRowRe = regexp.MustCompile(`^[A-Z#]+$`)
	nonAZRe   = regexp.MustCompile(`[^a-z]`)
)

type wordRun struct {
	direction string
	row       int
	col       int
	answer    string
}

// Validate mirrors every check performed by check_puzzle.py.
// It returns a slice of human-readable errors (empty slice means PASS).
func Validate(p Puzzle) []string {
	var errs []string

	if len(p.Grid) != GridSize {
		return []string{"grid must be 9 strings of 9 characters, A-Z or #"}
	}
	for _, r := range p.Grid {
		if len(r) != GridSize || !gridRowRe.MatchString(r) {
			return []string{"grid must be 9 strings of 9 characters, A-Z or #"}
		}
	}

	runs := extractRuns(p.Grid)
	words := make(map[string]Word, len(p.Words))
	answers := make(map[string]bool, len(p.Words))
	for _, w := range p.Words {
		words[w.ID] = w
		answers[w.Answer] = true
	}

	if len(p.Words) != WordCount || len(words) != WordCount {
		errs = append(errs, fmt.Sprintf("need exactly %d words with unique ids", WordCount))
	}
	if len(answers) != len(p.Words) {
		errs = append(errs, "duplicate answer")
	}

	listed := make(map[string]wordRun, len(words))
	for id, w := range words {
		listed[id] = wordRun{direction: w.Direction, row: w.Row, col: w.Col, answer: w.Answer}
	}

	allIDs := make(map[string]bool, len(runs)+len(listed))
	for id := range runs {
		allIDs[id] = true
	}
	for id := range listed {
		allIDs[id] = true
	}
	sortedIDs := make([]string, 0, len(allIDs))
	for id := range allIDs {
		sortedIDs = append(sortedIDs, id)
	}
	sort.Strings(sortedIDs)
	for _, id := range sortedIDs {
		rRun, rOK := runs[id]
		lRun, lOK := listed[id]
		if rOK != lOK || rRun != lRun {
			errs = append(errs, fmt.Sprintf("%s: grid has %v, words has %v", id, formatRun(rRun, rOK), formatRun(lRun, lOK)))
		}
	}

	if !isConnected(p.Grid) {
		errs = append(errs, "words are not all connected")
	}
	if _, err := time.Parse("2006-01-02", p.NewsDate); err != nil {
		errs = append(errs, "news_date must be YYYY-MM-DD")
	}
	if p.PuzzleID == "" {
		errs = append(errs, "puzzle_id is empty")
	}

	for _, id := range sortedKeys(words) {
		w := words[id]
		if len(w.Answer) < 3 {
			errs = append(errs, fmt.Sprintf("%s: answer shorter than 3 letters", id))
		}
		if !ValidTopics[w.Topic] {
			errs = append(errs, fmt.Sprintf("%s: unknown topic", id))
		}
		clueLetters := nonAZRe.ReplaceAllString(strings.ToLower(w.Clue), "")
		if strings.Contains(clueLetters, strings.ToLower(w.Answer)) {
			errs = append(errs, fmt.Sprintf("%s: clue contains the answer", id))
		}
		if !strings.HasPrefix(w.Source.URL, "http") {
			errs = append(errs, fmt.Sprintf("%s: bad source url", id))
		}
		if w.Source.PublishedDate != p.NewsDate {
			errs = append(errs, fmt.Sprintf("%s: source is not from news_date", id))
		}
	}

	errs = append(errs, validatePlays(p.Plays, words)...)
	return errs
}

func validatePlays(plays []Play, words map[string]Word) []string {
	var errs []string
	expected := make([]string, 0, len(MissLimits))
	for k := range MissLimits {
		expected = append(expected, k)
	}
	sort.Strings(expected)

	got := make([]string, 0, len(plays))
	for _, pl := range plays {
		got = append(got, pl.Persona)
	}
	sort.Strings(got)

	if strings.Join(got, ",") != strings.Join(expected, ",") {
		errs = append(errs, "need one play per persona")
	}

	for _, pl := range plays {
		limit, ok := MissLimits[pl.Persona]
		if !ok {
			continue
		}
		streak := 0
		solved := map[string]bool{}
		for _, a := range pl.Attempts {
			w, exists := words[a.Word]
			if !exists {
				errs = append(errs, fmt.Sprintf("%s: unknown word %s", pl.Persona, a.Word))
				continue
			}
			if streak >= limit {
				errs = append(errs, fmt.Sprintf("%s: kept playing after giving up", pl.Persona))
				break
			}
			if a.Guess == w.Answer {
				solved[a.Word] = true
				streak = 0
			} else {
				streak++
			}
		}
		if pl.GaveUp != (streak >= limit) {
			errs = append(errs, fmt.Sprintf("%s: gave_up does not match attempts", pl.Persona))
		}
		if pl.WordsSolved != len(solved) {
			errs = append(errs, fmt.Sprintf("%s: words_solved should be %d", pl.Persona, len(solved)))
		}
	}
	return errs
}

func extractRuns(grid []string) map[string]wordRun {
	at := func(r, c int) byte {
		if r < 0 || r >= GridSize || c < 0 || c >= GridSize {
			return '#'
		}
		return grid[r][c]
	}

	dirs := []struct {
		name   string
		suffix string
		dr, dc int
	}{
		{"across", "A", 0, 1},
		{"down", "D", 1, 0},
	}

	runs := map[string]wordRun{}
	n := 0
	for r := 0; r < GridSize; r++ {
		for c := 0; c < GridSize; c++ {
			if at(r, c) == '#' {
				continue
			}
			var started []struct {
				name   string
				suffix string
				word   string
			}
			for _, d := range dirs {
				if at(r-d.dr, c-d.dc) == '#' && at(r+d.dr, c+d.dc) != '#' {
					var b strings.Builder
					for y, x := r, c; at(y, x) != '#'; y, x = y+d.dr, x+d.dc {
						b.WriteByte(at(y, x))
					}
					started = append(started, struct {
						name   string
						suffix string
						word   string
					}{d.name, d.suffix, b.String()})
				}
			}
			if len(started) > 0 {
				n++
				for _, s := range started {
					runs[fmt.Sprintf("%d%s", n, s.suffix)] = wordRun{
						direction: s.name,
						row:       r + 1,
						col:       c + 1,
						answer:    s.word,
					}
				}
			}
		}
	}
	return runs
}

func isConnected(grid []string) bool {
	type cell struct{ r, c int }
	cells := map[cell]bool{}
	var start cell
	hasStart := false
	for r := 0; r < GridSize; r++ {
		for c := 0; c < GridSize; c++ {
			if grid[r][c] != '#' {
				pt := cell{r, c}
				cells[pt] = true
				if !hasStart {
					start = pt
					hasStart = true
				}
			}
		}
	}
	if !hasStart {
		return true
	}

	seen := map[cell]bool{}
	todo := []cell{start}
	for len(todo) > 0 {
		cur := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[cur] || !cells[cur] {
			continue
		}
		seen[cur] = true
		todo = append(todo,
			cell{cur.r + 1, cur.c},
			cell{cur.r - 1, cur.c},
			cell{cur.r, cur.c + 1},
			cell{cur.r, cur.c - 1},
		)
	}
	return len(seen) == len(cells)
}

func formatRun(r wordRun, ok bool) string {
	if !ok {
		return "<missing>"
	}
	return fmt.Sprintf("(%s, %d, %d, %s)", r.direction, r.row, r.col, r.answer)
}

func sortedKeys(m map[string]Word) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
