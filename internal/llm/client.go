package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Client is a minimal, OpenAI-compatible Chat Completions HTTP client.
type Client struct {
	baseURL    string
	apiKey     string
	maxRetries int
	baseDelay  time.Duration
	httpClient *http.Client

	mu    sync.Mutex
	usage map[string]UsageStats
}

// Request describes a single chat completion call expecting a JSON object response.
type Request struct {
	Role        string
	Model       string
	System      string
	User        string
	Temperature float64
	MaxTokens   int
}

// UsageStats tracks cumulative call and token counts for a given role.
type UsageStats struct {
	Calls            int `json:"calls"`
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// New creates a Client configured from OpenAI-compatible endpoint settings.
func New(baseURL, apiKey string, timeout time.Duration, maxRetries int) *Client {
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	if maxRetries < 0 {
		maxRetries = 0
	}
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		apiKey:     apiKey,
		maxRetries: maxRetries,
		baseDelay:  200 * time.Millisecond,
		httpClient: &http.Client{Timeout: timeout},
		usage:      map[string]UsageStats{},
	}
}

// Usage returns a snapshot of cumulative token usage keyed by role.
func (c *Client) Usage() map[string]UsageStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]UsageStats, len(c.usage))
	for k, v := range c.usage {
		out[k] = v
	}
	return out
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type chatRequest struct {
	Model           string          `json:"model"`
	Messages        []chatMessage   `json:"messages"`
	Temperature     float64         `json:"temperature"`
	MaxTokens       int             `json:"max_tokens,omitempty"`
	ReasoningEffort string          `json:"reasoning_effort,omitempty"`
	ResponseFormat  *responseFormat `json:"response_format,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// ChatJSON calls POST {baseURL}/chat/completions and unmarshals the JSON reply into out.
// If the provider rejects response_format with HTTP 400, it retries once without it.
func (c *Client) ChatJSON(ctx context.Context, req Request, out any) error {
	if req.Model == "" {
		return errors.New("llm: model is required")
	}
	raw, err := c.doChat(ctx, req, true)
	if err != nil {
		var statusErr *httpStatusError
		if errors.As(err, &statusErr) && statusErr.code == http.StatusBadRequest {
			lower := strings.ToLower(statusErr.body)
			if strings.Contains(lower, "response_format") || strings.Contains(lower, "json_validate_failed") {
				raw, err = c.doChat(ctx, req, false)
			}
		}
		if err != nil {
			return err
		}
	}

	cleaned := extractJSONObject(raw)
	if err := json.Unmarshal([]byte(cleaned), out); err != nil {
		// Some reasoning models occasionally return empty content on the first try; retry once.
		if retryRaw, retryErr := c.doChat(ctx, req, false); retryErr == nil {
			cleaned = extractJSONObject(retryRaw)
			if json.Unmarshal([]byte(cleaned), out) == nil {
				return nil
			}
		}
		return fmt.Errorf("llm: decode JSON response: %w", err)
	}
	return nil
}

type httpStatusError struct {
	code int
	body string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("llm: HTTP %d: %s", e.code, strings.TrimSpace(e.body))
}

func (c *Client) doChat(ctx context.Context, req Request, useJSONMode bool) (string, error) {
	payload := chatRequest{
		Model: req.Model,
		Messages: []chatMessage{
			{Role: "system", Content: req.System},
			{Role: "user", Content: req.User},
		},
		Temperature: req.Temperature,
		MaxTokens:   req.MaxTokens,
	}
	if useJSONMode {
		payload.ResponseFormat = &responseFormat{Type: "json_object"}
	}
	if strings.Contains(strings.ToLower(req.Model), "gpt-oss") {
		payload.ReasoningEffort = "low"
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("llm: marshal request: %w", err)
	}

	endpoint := c.baseURL + "/chat/completions"
	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if attempt > 0 {
			delay := c.baseDelay << (attempt - 1)
			var statusErr *httpStatusError
			if c.baseDelay >= 100*time.Millisecond && errors.As(lastErr, &statusErr) && statusErr.code == http.StatusTooManyRequests {
				delay = time.Duration(attempt) * 10 * time.Second
				fmt.Printf("llm: HTTP 429 rate-limit, retrying in %s (attempt %d/%d)...\n", delay, attempt+1, c.maxRetries+1)
			}
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(delay):
			}
		}

		content, retryable, err := c.sendOnce(ctx, endpoint, bodyBytes, req.Role)
		if err == nil {
			return content, nil
		}
		lastErr = err
		if !retryable {
			return "", err
		}
	}
	return "", fmt.Errorf("llm: request failed after %d attempts: %w", c.maxRetries+1, lastErr)
}

func (c *Client) sendOnce(ctx context.Context, endpoint string, bodyBytes []byte, role string) (string, bool, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", false, fmt.Errorf("llm: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("User-Agent", "paheli/1.0")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		return "", true, fmt.Errorf("llm: send request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", true, fmt.Errorf("llm: read response: %w", err)
	}

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return "", true, &httpStatusError{code: resp.StatusCode, body: string(respBody)}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", false, &httpStatusError{code: resp.StatusCode, body: string(respBody)}
	}

	var parsed chatResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", false, fmt.Errorf("llm: parse API response: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", false, fmt.Errorf("llm: API error: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return "", false, errors.New("llm: empty choices in response")
	}

	c.recordUsage(role, parsed.Usage.PromptTokens, parsed.Usage.CompletionTokens, parsed.Usage.TotalTokens)
	return parsed.Choices[0].Message.Content, false, nil
}

func (c *Client) recordUsage(role string, prompt, completion, total int) {
	if role == "" {
		role = "default"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.usage[role]
	st.Calls++
	st.PromptTokens += prompt
	st.CompletionTokens += completion
	if total == 0 {
		total = prompt + completion
	}
	st.TotalTokens += total
	c.usage[role] = st
}

// extractJSONObject strips optional markdown code fences and returns the outermost JSON object.
func extractJSONObject(s string) string {
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "```") {
		if nl := strings.IndexByte(trimmed, '\n'); nl != -1 {
			trimmed = trimmed[nl+1:]
		}
		trimmed = strings.TrimSuffix(strings.TrimSpace(trimmed), "```")
		trimmed = strings.TrimSpace(trimmed)
	}
	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start != -1 && end > start {
		return trimmed[start : end+1]
	}
	return trimmed
}
