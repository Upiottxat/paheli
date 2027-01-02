package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestChatJSONSuccessAndUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected auth header: %q", r.Header.Get("Authorization"))
		}
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if req.ResponseFormat == nil || req.ResponseFormat.Type != "json_object" {
			t.Errorf("expected json_object response_format, got %+v", req.ResponseFormat)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "{\"answer\":\"ALBUM\"}"}}],
			"usage": {"prompt_tokens": 12, "completion_tokens": 5, "total_tokens": 17}
		}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "test-key", 5*time.Second, 1)
	var out struct {
		Answer string `json:"answer"`
	}
	err := c.ChatJSON(context.Background(), Request{
		Role:        "player",
		Model:       "gpt-test",
		System:      "sys",
		User:        "usr",
		Temperature: 0,
	}, &out)
	if err != nil {
		t.Fatalf("ChatJSON failed: %v", err)
	}
	if out.Answer != "ALBUM" {
		t.Fatalf("expected ALBUM, got %q", out.Answer)
	}

	u := c.Usage()["player"]
	if u.Calls != 1 || u.PromptTokens != 12 || u.CompletionTokens != 5 || u.TotalTokens != 17 {
		t.Fatalf("unexpected usage: %+v", u)
	}
}

func TestChatJSONResponseFormatFallback(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"response_format is not supported"}}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"content": "Here is the JSON:\n` + "```json" + `\n{\"ok\":true}\n` + "```" + `"}}],
			"usage": {"prompt_tokens": 4, "completion_tokens": 6}
		}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, 0)
	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.ChatJSON(context.Background(), Request{Model: "m", System: "s", User: "u"}, &out); err != nil {
		t.Fatalf("expected fallback to succeed, got %v", err)
	}
	if !out.OK || atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("unexpected result ok=%v calls=%d", out.OK, calls)
	}
	if c.Usage()["default"].TotalTokens != 10 {
		t.Fatalf("expected computed total_tokens 10, got %+v", c.Usage()["default"])
	}
}

func TestChatJSONRetryOn429And500(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("rate limited"))
			return
		}
		if n == 2 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"done\":true}"}}]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, 2)
	c.baseDelay = time.Millisecond
	var out struct {
		Done bool `json:"done"`
	}
	if err := c.ChatJSON(context.Background(), Request{Role: "creator", Model: "m"}, &out); err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if !out.Done || atomic.LoadInt32(&calls) != 3 {
		t.Fatalf("unexpected done=%v calls=%d", out.Done, calls)
	}
}

func TestChatJSONErrors(t *testing.T) {
	t.Run("missing model", func(t *testing.T) {
		c := New("http://example.com", "k", 0, -1)
		var out map[string]any
		if err := c.ChatJSON(context.Background(), Request{}, &out); err == nil {
			t.Fatal("expected error for missing model")
		}
	})

	t.Run("non-retryable 401", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("bad key"))
		}))
		defer srv.Close()
		c := New(srv.URL, "k", 2*time.Second, 2)
		var out map[string]any
		err := c.ChatJSON(context.Background(), Request{Model: "m"}, &out)
		if err == nil || !strings.Contains(err.Error(), "401") {
			t.Fatalf("expected 401 error, got %v", err)
		}
	})

	t.Run("empty choices", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[]}`))
		}))
		defer srv.Close()
		c := New(srv.URL, "k", 2*time.Second, 0)
		var out map[string]any
		if err := c.ChatJSON(context.Background(), Request{Model: "m"}, &out); err == nil {
			t.Fatal("expected error for empty choices")
		}
	})

	t.Run("invalid JSON content", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"not json"}}]}`))
		}))
		defer srv.Close()
		c := New(srv.URL, "k", 2*time.Second, 0)
		var out map[string]any
		if err := c.ChatJSON(context.Background(), Request{Model: "m"}, &out); err == nil {
			t.Fatal("expected error for invalid JSON content")
		}
	})

	t.Run("api error payload", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"error":{"message":"quota exceeded"}}`))
		}))
		defer srv.Close()
		c := New(srv.URL, "k", 2*time.Second, 0)
		var out map[string]any
		if err := c.ChatJSON(context.Background(), Request{Model: "m"}, &out); err == nil {
			t.Fatal("expected error for API error payload")
		}
	})
}

func TestExtractJSONObject(t *testing.T) {
	in := "```json\n{\"a\": 1}\n```"
	if got := extractJSONObject(in); got != `{"a": 1}` {
		t.Fatalf("unexpected extracted JSON: %q", got)
	}
	if got := extractJSONObject("plain text"); got != "plain text" {
		t.Fatalf("unexpected passthrough: %q", got)
	}
}

func TestChatJSONValidateFailedAndReasoningEffort(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n == 1 {
			var req chatRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.ReasoningEffort != "low" {
				t.Errorf("expected reasoning_effort=low for gpt-oss, got %q", req.ReasoningEffort)
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"json_validate_failed"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":true}"}}]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, 0)
	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.ChatJSON(context.Background(), Request{Model: "openai/gpt-oss-20b"}, &out); err != nil {
		t.Fatalf("expected json_validate_failed fallback to succeed, got %v", err)
	}
	if !out.OK || atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("unexpected ok=%v calls=%d", out.OK, calls)
	}
}

func TestChatJSONEmptyContentRetry(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":""}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":true}"}}]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, 0)
	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.ChatJSON(context.Background(), Request{Model: "m"}, &out); err != nil {
		t.Fatalf("expected empty content retry to succeed, got %v", err)
	}
	if !out.OK || atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("unexpected ok=%v calls=%d", out.OK, calls)
	}
}
