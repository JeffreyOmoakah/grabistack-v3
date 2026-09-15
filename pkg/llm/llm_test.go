package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, url string) *Client {
	t.Helper()
	return New(Config{BaseURL: url, APIKey: "k", Model: "test-model", Timeout: 2 * time.Second})
}

func TestCompleteJSON_CleanObject(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"queries\":[\"a\",\"b\"]}"}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL)

	var out struct {
		Queries []string `json:"queries"`
	}
	got, usage, err := c.CompleteJSON(context.Background(), "sys", "user", 512)
	if err != nil {
		t.Fatalf("CompleteJSON: %v", err)
	}
	if err := json.Unmarshal(got, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(out.Queries) != 2 {
		t.Fatalf("want 2 queries, got %v", out.Queries)
	}
	if usage.TotalTokens != 15 {
		t.Fatalf("usage not reported: %+v", usage)
	}
}

func TestCompleteJSON_ExtractsFromPaddedText(t *testing.T) {
	// Reasoning models pad JSON with prose (see .env note on gpt-oss).
	padded := "Let me think about it...\n{\"verdict\":\"niche\",\"score\":3}\nHope that helps!"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content, _ := json.Marshal(padded)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + string(content) + `}}],"usage":{}}`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL)

	got, _, err := c.CompleteJSON(context.Background(), "s", "u", 512)
	if err != nil {
		t.Fatalf("extract failed: %v", err)
	}
	var v map[string]any
	if err := json.Unmarshal(got, &v); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	if v["verdict"] != "niche" {
		t.Fatalf("wrong verdict: %v", v)
	}
}

func TestCompleteJSON_BracesInsideStrings(t *testing.T) {
	padded := `{"body":"he said {not a json}","n":1} trailing`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content, _ := json.Marshal(padded)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + string(content) + `}}]}`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL)

	got, _, err := c.CompleteJSON(context.Background(), "s", "u", 512)
	if err != nil {
		t.Fatalf("extract failed: %v", err)
	}
	var v struct {
		Body string `json:"body"`
		N    int    `json:"n"`
	}
	if err := json.Unmarshal(got, &v); err != nil || v.N != 1 || v.Body != "he said {not a json}" {
		t.Fatalf("parse wrong: %+v err=%v", v, err)
	}
}

func TestCompleteJSON_Unauthorized_NoRetry(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL)

	_, _, err := c.CompleteJSON(context.Background(), "s", "u", 16)
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("want ErrUnauthorized, got %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("401 must not retry, got %d", calls.Load())
	}
}

func TestCompleteJSON_RetriesThenSucceeds(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{}"}}],"usage":{"total_tokens":3}}`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL)

	got, _, err := c.CompleteJSON(context.Background(), "s", "u", 16)
	if err != nil {
		t.Fatalf("want success after retry: %v", err)
	}
	if string(got) != "{}" {
		t.Fatalf("wrong payload: %s", got)
	}
	if calls.Load() != 2 {
		t.Fatalf("want 2 attempts, got %d", calls.Load())
	}
}

func TestExtractJSON_InvalidReturnsError(t *testing.T) {
	if _, err := extractJSON("no json here at all"); err == nil {
		t.Fatal("expected error for text without JSON")
	}
	if _, err := extractJSON("{\"unterminated\": true"); err == nil {
		t.Fatal("expected error for unterminated JSON")
	}
}

func TestCompleteJSON_429WaitsCooldownThenSucceeds(t *testing.T) {
	oldWait := rateLimitWait
	rateLimitWait = 10 * time.Millisecond
	defer func() { rateLimitWait = oldWait }()

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached (TPM): Limit 8000"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{}"}}],"usage":{"total_tokens":2}}`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL)

	if _, _, err := c.CompleteJSON(context.Background(), "s", "u", 16); err != nil {
		t.Fatalf("want success after 429 cooldown: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("want 2 attempts, got %d", calls.Load())
	}
}

func TestCompleteJSON_Second429GivesUp(t *testing.T) {
	oldWait := rateLimitWait
	rateLimitWait = 10 * time.Millisecond
	defer func() { rateLimitWait = oldWait }()

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached (TPM): Limit 8000"}}`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL)

	_, _, err := c.CompleteJSON(context.Background(), "s", "u", 16)
	if err == nil {
		t.Fatal("persistent 429 must fail after one cooldown+retry")
	}
	if !strings.Contains(err.Error(), "rate limit persists") {
		t.Fatalf("error should explain the prompt-vs-window mismatch: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("want exactly 2 attempts, got %d", calls.Load())
	}
}
