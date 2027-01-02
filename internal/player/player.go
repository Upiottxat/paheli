package player

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"paheli/internal/llm"
	"paheli/internal/news"
	"paheli/internal/schema"
)

// PersonaOrder defines the deterministic order in which personas play each puzzle.
var PersonaOrder = []string{
	"sports_fan",
	"entertainment_fan",
	"current_affairs_fan",
}

// personaDescriptions provides short, frozen framing text for each persona.
var personaDescriptions = map[string]string{
	"sports_fan":          "a sports fan who reads full articles on cricket, football, and other sports, and only headlines on everything else",
	"entertainment_fan":   "an entertainment fan who reads full articles on films, music, and celebrities, and only headlines on everything else",
	"current_affairs_fan": "a current affairs fan who reads full articles on politics, business, and tech, and only headlines on everything else",
}

// JSONCaller is satisfied by *llm.Client and test fakes.
type JSONCaller interface {
	ChatJSON(ctx context.Context, req llm.Request, out any) error
}

// PlayerClue intentionally omits Answer, Topic, and Source URL so the player is strictly blind.
type PlayerClue struct {
	ID        string `json:"id"`
	Direction string `json:"direction"`
	Length    int    `json:"length"`
	Clue      string `json:"clue"`
	Pattern   string `json:"pattern"`
}

// PlayerInput is the exact JSON payload serialized to the blind player LLM on each pass.
type PlayerInput struct {
	Persona   string             `json:"persona"`
	Pass      int                `json:"pass"`
	MissLimit int                `json:"miss_limit"`
	News      []news.PersonaView `json:"news"`
	Unsolved  []PlayerClue       `json:"unsolved"`
}

type batchAttempt struct {
	Word  string `json:"word"`
	Guess string `json:"guess"`
}

type batchResponse struct {
	Attempts []batchAttempt `json:"attempts"`
}

// Agent runs the frozen, stateless, blind 3-persona crossword player using a 2-pass strategy:
// Pass 1 commits confident guesses (ordered strongest-first); Pass 2 retries remaining clues
// with crossing letters revealed by Pass 1 solves.
type Agent struct {
	llm   JSONCaller
	model string
}

// New creates a Player Agent backed by caller and model.
func New(caller JSONCaller, model string) *Agent {
	return &Agent{llm: caller, model: model}
}

// PlayAll runs all three personas independently on the same puzzle and news bundle.
func (a *Agent) PlayAll(ctx context.Context, puzzle schema.Puzzle, bundle news.DayBundle) ([]schema.Play, error) {
	plays := make([]schema.Play, 0, len(PersonaOrder))
	for _, persona := range PersonaOrder {
		pl, err := a.PlayPersona(ctx, persona, puzzle, bundle)
		if err != nil {
			return nil, fmt.Errorf("player (%s): %w", persona, err)
		}
		plays = append(plays, pl)
	}
	return plays, nil
}

// PlayPersona runs a single persona with strict information isolation and crossing-letter reveals.
func (a *Agent) PlayPersona(ctx context.Context, persona string, puzzle schema.Puzzle, bundle news.DayBundle) (schema.Play, error) {
	limit, ok := schema.MissLimits[persona]
	if !ok {
		return schema.Play{}, fmt.Errorf("unknown persona %q", persona)
	}

	wordsByID := make(map[string]schema.Word, len(puzzle.Words))
	remaining := make([]string, 0, len(puzzle.Words))
	for _, w := range puzzle.Words {
		wordsByID[w.ID] = w
		remaining = append(remaining, w.ID)
	}

	// Harness-side blank board storing only letters that THIS persona has already solved.
	var board [schema.GridSize][schema.GridSize]byte
	for r := 0; r < schema.GridSize; r++ {
		for c := 0; c < schema.GridSize; c++ {
			if puzzle.Grid[r][c] == '#' {
				board[r][c] = '#'
			} else {
				board[r][c] = '_'
			}
		}
	}

	rawNews := bundle.ForPersona(persona)
	newsView := make([]news.PersonaView, 0, len(rawNews))
	for _, v := range rawNews {
		if len(v.Body) > 160 {
			v.Body = v.Body[:160]
		}
		newsView = append(newsView, v)
	}

	var attempts []schema.Attempt
	streak := 0
	solved := 0

	for pass := 1; pass <= 2 && len(remaining) > 0 && streak < limit; pass++ {
		unsolved := make([]PlayerClue, 0, len(remaining))
		for _, id := range remaining {
			w := wordsByID[id]
			unsolved = append(unsolved, PlayerClue{
				ID:        w.ID,
				Direction: w.Direction,
				Length:    len(w.Answer),
				Clue:      w.Clue,
				Pattern:   wordPattern(&board, w),
			})
		}

		sysPrompt := buildSystemPrompt(persona, pass)
		input := PlayerInput{
			Persona:   persona,
			Pass:      pass,
			MissLimit: limit,
			News:      newsView,
			Unsolved:  unsolved,
		}
		payloadBytes, _ := json.Marshal(input)

		var resp batchResponse
		err := a.llm.ChatJSON(ctx, llm.Request{
			Role:        "player",
			Model:       a.model,
			System:      sysPrompt,
			User:        string(payloadBytes),
			Temperature: 0.0,
			MaxTokens:   1024,
		}, &resp)
		if err != nil {
			return schema.Play{}, err
		}

		// Record submitted guesses in order, keeping blanks deferred during Pass 1.
		for _, item := range resp.Attempts {
			if streak >= limit || len(remaining) == 0 {
				break
			}
			id := strings.TrimSpace(item.Word)
			idx := indexOf(remaining, id)
			if idx == -1 {
				continue
			}
			guess := strings.ToUpper(strings.TrimSpace(item.Guess))
			if pass == 1 && guess == "" {
				// Skip uncertain clues on Pass 1 so crossing letters can unlock them on Pass 2.
				continue
			}

			remaining = append(remaining[:idx], remaining[idx+1:]...)
			attempts = append(attempts, schema.Attempt{Word: id, Guess: guess})
			target := wordsByID[id]
			if guess == target.Answer {
				solved++
				streak = 0
				revealWord(&board, target)
			} else {
				streak++
			}
		}

		// On Pass 2 (final pass), any clue omitted by the LLM counts as an empty-guess miss.
		if pass == 2 {
			for len(remaining) > 0 && streak < limit {
				id := remaining[0]
				remaining = remaining[1:]
				attempts = append(attempts, schema.Attempt{Word: id, Guess: ""})
				streak++
			}
		}
	}

	return schema.Play{
		Persona:     persona,
		Attempts:    attempts,
		GaveUp:      streak >= limit,
		WordsSolved: solved,
	}, nil
}

func buildSystemPrompt(persona string, pass int) string {
	base := fmt.Sprintf(
		"You are %s playing a 9x9 news crossword. You have NO memory of previous puzzles. "+
			"Use ONLY the provided news view, clues, and revealed crossing letters (pattern). "+
			"Do not invent facts outside the provided news. "+
			"Respond strictly with JSON: {\"attempts\":[{\"word\":\"<id>\",\"guess\":\"<UPPERCASE A-Z or empty>\"}]}.",
		personaDescriptions[persona],
	)
	if pass == 1 {
		return base + " This is Pass 1: list ONLY the clues you are genuinely confident about, ordered from most confident to least confident. Leave unsure clues out so crossing letters can help in Pass 2."
	}
	return base + " This is Pass 2 (final pass): use the newly revealed crossing letter patterns to attempt every remaining unsolved clue. Use \"\" if you still cannot solve it."
}

func wordPattern(board *[schema.GridSize][schema.GridSize]byte, w schema.Word) string {
	dr, dc := 0, 1
	if w.Direction == "down" {
		dr, dc = 1, 0
	}
	var sb strings.Builder
	for i := 0; i < len(w.Answer); i++ {
		r := (w.Row - 1) + dr*i
		c := (w.Col - 1) + dc*i
		sb.WriteByte(board[r][c])
	}
	return sb.String()
}

func revealWord(board *[schema.GridSize][schema.GridSize]byte, w schema.Word) {
	dr, dc := 0, 1
	if w.Direction == "down" {
		dr, dc = 1, 0
	}
	for i := 0; i < len(w.Answer); i++ {
		r := (w.Row - 1) + dr*i
		c := (w.Col - 1) + dc*i
		board[r][c] = w.Answer[i]
	}
}

func indexOf(slice []string, target string) int {
	for i, s := range slice {
		if s == target {
			return i
		}
	}
	return -1
}
