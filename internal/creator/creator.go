package creator

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"paheli/internal/grid"
	"paheli/internal/llm"
	"paheli/internal/news"
	"paheli/internal/schema"
)

var (
	alphaOnlyRe   = regexp.MustCompile(`^[A-Z]+$`)
	clueLettersRe = regexp.MustCompile(`[^a-z]`)
)

// JSONCaller is satisfied by *llm.Client and test fakes.
type JSONCaller interface {
	ChatJSON(ctx context.Context, req llm.Request, out any) error
}

// Brief conveys the creator's current learned policy instructions.
type Brief struct {
	TopicTargets        map[string]int
	TargetHeadlineShare float64
	MinWordLength       int
	MaxWordLength       int
	ClueDifficulty      string
	ClueRules           []string
	CandidateRules      []string
}

// Agent turns one day's news into a valid 9x9, 8-word connected crossword puzzle.
type Agent struct {
	llm   JSONCaller
	model string
}

// New creates a Creator Agent using the provided LLM client and model name.
func New(caller JSONCaller, model string) *Agent {
	return &Agent{llm: caller, model: model}
}

type rawCandidatesResponse struct {
	Candidates []struct {
		Answer    string `json:"answer"`
		Clue      string `json:"clue"`
		Topic     string `json:"topic"`
		ArticleID string `json:"article_id"`
	} `json:"candidates"`
}

// Create extracts news-backed candidates via the LLM, sanitizes them, and builds a valid puzzle.
func (a *Agent) Create(ctx context.Context, puzzleID string, bundle news.DayBundle, brief Brief) (schema.Puzzle, error) {
	if brief.MinWordLength < 3 {
		brief.MinWordLength = 3
	}
	if brief.MaxWordLength <= 0 || brief.MaxWordLength > schema.GridSize {
		brief.MaxWordLength = schema.GridSize
	}

	articlesByID := make(map[string]news.Article, len(bundle.Articles))
	for _, art := range bundle.Articles {
		articlesByID[art.ID] = art
	}

	sysPrompt := "You are an expert daily news crossword creator. Return strictly valid JSON."
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		useBrief := brief
		extraNote := ""
		if attempt > 0 {
			useBrief.MinWordLength = 3
			useBrief.MaxWordLength = schema.GridSize
			extraNote = "\nIMPORTANT: Provide at least 35 distinct, SHORT (3-7 letter), common-vowel English words (A, E, I, O, R, S, T, N) so they intersect easily in a 9x9 grid. Make sure NO clue contains its answer string.\n"
		}

		var resp rawCandidatesResponse
		err := a.llm.ChatJSON(ctx, llm.Request{
			Role:        "creator",
			Model:       a.model,
			System:      sysPrompt,
			User:        buildPrompt(bundle, useBrief) + extraNote,
			Temperature: 0.4 + float64(attempt)*0.15,
			MaxTokens:   2500,
		}, &resp)
		if err != nil {
			lastErr = fmt.Errorf("creator: llm extract candidates: %w", err)
			if attempt == 0 {
				return schema.Puzzle{}, lastErr
			}
			continue
		}

		candidates := sanitizeCandidates(resp, articlesByID, bundle.Date, useBrief)
		gridRows, words, err := grid.Build(puzzleID, bundle.Date, candidates, grid.Options{
			TargetTopics:        useBrief.TopicTargets,
			TargetHeadlineShare: useBrief.TargetHeadlineShare,
			MaxSolutions:        80,
			TimeBudget:          3 * time.Second,
		})
		if err == nil {
			return schema.Puzzle{
				PuzzleID: puzzleID,
				NewsDate: bundle.Date,
				Grid:     gridRows,
				Words:    words,
				Plays:    []schema.Play{},
			}, nil
		}
		lastErr = fmt.Errorf("creator: %w (sanitized=%d)", err, len(candidates))
	}
	return schema.Puzzle{}, lastErr
}

func buildPrompt(bundle news.DayBundle, brief Brief) string {
	type slimArticle struct {
		ID    string `json:"id"`
		Topic string `json:"topic"`
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	slim := make([]slimArticle, 0, len(bundle.Articles))
	perTopic := map[string]int{}
	for _, a := range bundle.Articles {
		if perTopic[a.Topic] >= 5 {
			continue
		}
		perTopic[a.Topic]++
		body := a.Body
		if len(body) > 180 {
			body = body[:180]
		}
		slim = append(slim, slimArticle{ID: a.ID, Topic: a.Topic, Title: a.Title, Body: body})
	}
	articlesJSON, _ := json.Marshal(slim)

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Create 28-36 crossword word candidates from the %s news articles below.\n", bundle.Date))
	sb.WriteString(fmt.Sprintf("- Answer: uppercase A-Z only, length %d to %d letters, common vowels so words intersect easily.\n", brief.MinWordLength, brief.MaxWordLength))
	sb.WriteString("- Clue: crisp, fun crossword clue that NEVER contains the answer letters as a contiguous substring.\n")
	sb.WriteString(fmt.Sprintf("- Difficulty: %s. Target headline-answerable share: %.2f.\n", brief.ClueDifficulty, brief.TargetHeadlineShare))
	if len(brief.TopicTargets) > 0 {
		b, _ := json.Marshal(brief.TopicTargets)
		sb.WriteString(fmt.Sprintf("- Target topic mix for final 8 words: %s\n", string(b)))
	}
	for _, r := range brief.ClueRules {
		sb.WriteString("- Clue rule: " + r + "\n")
	}
	for _, r := range brief.CandidateRules {
		sb.WriteString("- Candidate rule: " + r + "\n")
	}
	sb.WriteString("\nReturn JSON object: {\"candidates\":[{\"answer\":\"...\",\"clue\":\"...\",\"topic\":\"sports|entertainment|current_affairs|other\",\"article_id\":\"...\"}]}\n")
	sb.WriteString("\nArticles:\n")
	sb.Write(articlesJSON)
	return sb.String()
}

func sanitizeCandidates(resp rawCandidatesResponse, articles map[string]news.Article, newsDate string, brief Brief) []grid.Candidate {
	seen := map[string]bool{}
	var out []grid.Candidate
	for _, c := range resp.Candidates {
		ans := strings.ToUpper(strings.TrimSpace(c.Answer))
		if !alphaOnlyRe.MatchString(ans) {
			continue
		}
		if len(ans) < brief.MinWordLength || len(ans) > brief.MaxWordLength {
			continue
		}
		if seen[ans] {
			continue
		}
		clue := strings.TrimSpace(c.Clue)
		if clue == "" {
			continue
		}
		if strings.Contains(clueLettersRe.ReplaceAllString(strings.ToLower(clue), ""), strings.ToLower(ans)) {
			continue
		}
		art, ok := articles[c.ArticleID]
		if !ok || art.PublishedDate != newsDate || !strings.HasPrefix(art.URL, "http") {
			continue
		}
		topic := strings.TrimSpace(c.Topic)
		if !schema.ValidTopics[topic] {
			topic = art.Topic
		}
		if !schema.ValidTopics[topic] {
			continue
		}
		inHeadline := strings.Contains(strings.ToLower(art.Title), strings.ToLower(ans))
		seen[ans] = true
		out = append(out, grid.Candidate{
			Answer:     ans,
			Clue:       clue,
			Topic:      topic,
			Source:     schema.Source{Title: art.Title, URL: art.URL, PublishedDate: art.PublishedDate},
			InHeadline: inHeadline,
		})
	}
	return out
}
