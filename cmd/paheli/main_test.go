package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"paheli/internal/news"
	"paheli/internal/policy"
	"paheli/internal/schema"
)

func TestParseDates(t *testing.T) {
	dates, err := parseDates("2026-12-25, 2026-12-26")
	if err != nil || len(dates) != 2 {
		t.Fatalf("unexpected parseDates result: %v %v", dates, err)
	}
	if _, err := parseDates(""); err == nil {
		t.Fatal("expected error for empty dates")
	}
	if _, err := parseDates("not-a-date"); err == nil {
		t.Fatal("expected error for bad date")
	}
}

func TestRunValidateAndDispatchErrors(t *testing.T) {
	sample := filepath.Join("..", "..", "sample_puzzle.json")
	if err := run(context.Background(), []string{"validate", sample}); err != nil {
		t.Fatalf("validate sample failed: %v", err)
	}
	if err := run(context.Background(), nil); err == nil {
		t.Fatal("expected usage error")
	}
	if err := run(context.Background(), []string{"unknown"}); err == nil {
		t.Fatal("expected unknown command error")
	}
	if err := run(context.Background(), []string{"validate"}); err == nil {
		t.Fatal("expected error for missing validate args")
	}
	if err := run(context.Background(), []string{"validate", filepath.Join(t.TempDir(), "missing.json")}); err == nil {
		t.Fatal("expected error for missing puzzle file")
	}

	// Puzzle with invalid fields fails validation cleanly.
	badPuz := filepath.Join(t.TempDir(), "bad.json")
	if err := schema.SavePuzzle(badPuz, schema.Puzzle{PuzzleID: "x", NewsDate: "2026-12-25"}); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"validate", badPuz}); err == nil {
		t.Fatal("expected validation failure for incomplete puzzle")
	}
}

func writeTestEnv(t *testing.T, baseURL string) string {
	t.Helper()
	t.Setenv("LLM_BASE_URL", baseURL)
	t.Setenv("LLM_API_KEY", "test-key")
	t.Setenv("LLM_MODEL", "test-model")
	t.Setenv("LLM_CREATOR_MODEL", "")
	t.Setenv("LLM_REFLECTOR_MODEL", "")
	t.Setenv("LLM_PLAYER_MODEL", "")
	t.Setenv("GUARDIAN_API_KEY", "")

	envPath := filepath.Join(t.TempDir(), ".env")
	content := "LLM_BASE_URL=" + baseURL + "\nLLM_API_KEY=test-key\nLLM_MODEL=test-model\nNEWS_TZ=UTC\n"
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return envPath
}

func writeCachedNews(t *testing.T, dir, date string) {
	t.Helper()
	b := news.DayBundle{
		Date:     date,
		Provider: "test",
		Articles: []news.Article{
			{ID: "a1", Title: "Trailer breaks record", URL: "https://example.com/1", PublishedDate: date, Topic: "entertainment", Body: "Preview"},
			{ID: "a2", Title: "Wicket seals win", URL: "https://example.com/2", PublishedDate: date, Topic: "sports", Body: "Cricket"},
			{ID: "a3", Title: "City budget passed", URL: "https://example.com/3", PublishedDate: date, Topic: "current_affairs", Body: "Budget"},
		},
	}
	if err := news.SaveBundle(dir, b); err != nil {
		t.Fatal(err)
	}
}

func mockOpenAIServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body := `{"choices":[{"message":{"content":"{\"word\":\"1D\",\"guess\":\"\"}"}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
		buf := make([]byte, 4096)
		n, _ := r.Body.Read(buf)
		reqStr := string(buf[:n])
		if containsAll(reqStr, "Create 28-36 crossword") {
			body = `{"choices":[{"message":{"content":"{\"candidates\":[{\"answer\":\"TRAILER\",\"clue\":\"Two-minute preview\",\"topic\":\"entertainment\",\"article_id\":\"a1\"},{\"answer\":\"WICKET\",\"clue\":\"Falls on final ball\",\"topic\":\"sports\",\"article_id\":\"a2\"},{\"answer\":\"ALBUM\",\"clue\":\"Midnight record drop\",\"topic\":\"entertainment\",\"article_id\":\"a1\"},{\"answer\":\"BUDGET\",\"clue\":\"Annual spending plan\",\"topic\":\"current_affairs\",\"article_id\":\"a3\"},{\"answer\":\"MEDAL\",\"clue\":\"Prize for sprinter\",\"topic\":\"sports\",\"article_id\":\"a2\"},{\"answer\":\"MERGER\",\"clue\":\"Two airlines unite\",\"topic\":\"current_affairs\",\"article_id\":\"a3\"},{\"answer\":\"ACTOR\",\"clue\":\"Performer turning director\",\"topic\":\"entertainment\",\"article_id\":\"a1\"},{\"answer\":\"SINGER\",\"clue\":\"Added five tour dates\",\"topic\":\"entertainment\",\"article_id\":\"a1\"}]}"}}],"usage":{"prompt_tokens":20,"completion_tokens":40,"total_tokens":60}}`
		} else if containsAll(reqStr, "PolicyPatch") {
			body = `{"choices":[{"message":{"content":"{\"diagnosis\":\"all pass\",\"patch\":{\"clue_difficulty\":\"easy\",\"rationale\":\"ok\"}}"}}],"usage":{"prompt_tokens":10,"completion_tokens":10,"total_tokens":20}}`
		}
		_, _ = w.Write([]byte(body))
	}))
}

func containsAll(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && indexOf(s, sub) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestRunFetchAndBuildEngine(t *testing.T) {
	dir := t.TempDir()
	newsDir := filepath.Join(dir, "news")
	writeCachedNews(t, newsDir, "2026-12-25")
	envPath := writeTestEnv(t, "http://127.0.0.1:1")

	if err := run(context.Background(), []string{"fetch", "--env", envPath, "--dir", newsDir, "--dates", "2026-12-25"}); err != nil {
		t.Fatalf("run fetch (cached) failed: %v", err)
	}
	if err := run(context.Background(), []string{"fetch", "--env", envPath, "--dir", newsDir}); err == nil {
		t.Fatal("expected error for missing --dates")
	}

	t.Setenv("LLM_BASE_URL", "")
	badEnv := filepath.Join(dir, "empty.env")
	if err := os.WriteFile(badEnv, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := buildEngine(badEnv, newsDir); err == nil {
		t.Fatal("expected ValidateLLM error for empty env")
	}
	t.Setenv("LLM_BASE_URL", "http://127.0.0.1:1")
	if _, _, err := buildEngine(envPath, newsDir); err != nil {
		t.Fatalf("buildEngine failed: %v", err)
	}
}

func TestRunTrainFinalAblationEndToEnd(t *testing.T) {
	srv := mockOpenAIServer(t)
	defer srv.Close()

	dir := t.TempDir()
	envPath := writeTestEnv(t, srv.URL)
	newsDir := filepath.Join(dir, "news")
	writeCachedNews(t, newsDir, "2026-12-25")

	trainOut := filepath.Join(dir, "train")
	if err := run(context.Background(), []string{"train", "--env", envPath, "--news-dir", newsDir, "--dates", "2026-12-25", "--out", trainOut}); err != nil {
		t.Fatalf("run train failed: %v", err)
	}

	v0Path := filepath.Join(trainOut, "policies", "policy_v0.json")
	v1Path := filepath.Join(trainOut, "policies", "policy_v1.json")
	finalOut := filepath.Join(dir, "final")
	if err := run(context.Background(), []string{"final", "--env", envPath, "--news-dir", newsDir, "--policy", v1Path, "--dates", "2026-12-25", "--out", finalOut}); err != nil {
		t.Fatalf("run final failed: %v", err)
	}

	ablOut := filepath.Join(dir, "ablation.json")
	if err := run(context.Background(), []string{"ablation", "--env", envPath, "--news-dir", newsDir, "--v0", v0Path, "--v5", v1Path, "--dates", "2026-12-25", "--out", ablOut}); err != nil {
		t.Fatalf("run ablation failed: %v", err)
	}

	// Error paths for missing flags/policies.
	if err := run(context.Background(), []string{"train", "--env", envPath}); err == nil {
		t.Fatal("expected train error for missing dates")
	}
	if err := run(context.Background(), []string{"final", "--env", envPath}); err == nil {
		t.Fatal("expected final error for missing dates")
	}
	if err := run(context.Background(), []string{"final", "--env", envPath, "--dates", "2026-12-25", "--policy", filepath.Join(dir, "missing.json")}); err == nil {
		t.Fatal("expected final error for missing policy")
	}
	if err := run(context.Background(), []string{"ablation", "--env", envPath}); err == nil {
		t.Fatal("expected ablation error for missing dates")
	}
	if err := run(context.Background(), []string{"ablation", "--env", envPath, "--dates", "2026-12-25", "--v0", filepath.Join(dir, "missing.json")}); err == nil {
		t.Fatal("expected ablation error for missing v0 policy")
	}

	_ = policy.DefaultV0()
}
