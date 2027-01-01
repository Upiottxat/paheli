package schema

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const (
	GridSize  = 9
	WordCount = 8
)

// MissLimits maps each player persona to its consecutive-miss give-up limit.
var MissLimits = map[string]int{
	"sports_fan":          3,
	"entertainment_fan":   4,
	"current_affairs_fan": 6,
}

// ValidTopics enumerates the allowed word topic tags.
var ValidTopics = map[string]bool{
	"sports":          true,
	"entertainment":   true,
	"current_affairs": true,
	"other":           true,
}

// Puzzle matches the assignment JSON format verified by check_puzzle.py.
type Puzzle struct {
	PuzzleID string   `json:"puzzle_id"`
	NewsDate string   `json:"news_date"`
	Grid     []string `json:"grid"`
	Words    []Word   `json:"words"`
	Plays    []Play   `json:"plays"`
}

// Word is a single placed crossword entry with its clue and source citation.
type Word struct {
	ID        string `json:"id"`
	Direction string `json:"direction"`
	Row       int    `json:"row"`
	Col       int    `json:"col"`
	Answer    string `json:"answer"`
	Clue      string `json:"clue"`
	Topic     string `json:"topic"`
	Source    Source `json:"source"`
}

// Source cites the news article supporting a clue and answer.
type Source struct {
	Title         string `json:"title"`
	URL           string `json:"url"`
	PublishedDate string `json:"published_date"`
}

// Play records one persona's play session on a puzzle.
type Play struct {
	Persona     string    `json:"persona"`
	Attempts    []Attempt `json:"attempts"`
	GaveUp      bool      `json:"gave_up"`
	WordsSolved int       `json:"words_solved"`
}

// Attempt records one guess for a crossword word ID.
type Attempt struct {
	Word  string `json:"word"`
	Guess string `json:"guess"`
}

// LoadPuzzle reads and unmarshals a puzzle JSON file.
func LoadPuzzle(path string) (Puzzle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Puzzle{}, fmt.Errorf("read puzzle %q: %w", path, err)
	}
	var p Puzzle
	if err := json.Unmarshal(data, &p); err != nil {
		return Puzzle{}, fmt.Errorf("decode puzzle %q: %w", path, err)
	}
	return p, nil
}

// SavePuzzle marshals p as indented JSON and writes it to path, creating parent directories.
func SavePuzzle(path string, p Puzzle) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("mkdir %q: %w", filepath.Dir(path), err)
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("encode puzzle: %w", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write puzzle %q: %w", path, err)
	}
	return nil
}
