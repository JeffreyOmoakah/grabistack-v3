// Package llm is a minimal OpenAI-compatible chat client (Groq, MiMo, or any
// provider speaking /chat/completions). It owns wire I/O and JSON extraction
// only — it knows nothing about Reddit or Grabistack.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Config comes from env (LLM_API_URL / LLM_API_KEY / LLM_MODEL).
type Config struct {
	BaseURL string
	APIKey  string
	Model   string
	Timeout time.Duration
	// ReasoningEffort, when set (e.g. "low"), is sent for reasoning models
	// (gpt-oss et al.) so extraction tasks don't burn the completion budget
	// on hidden chain-of-thought. Empty = header omitted.
	ReasoningEffort string
}

// ErrUnauthorized maps to a dead or out-of-credit LLM key: fail fast (PRD §8).
var ErrUnauthorized = errors.New("llm: unauthorized (401) — key invalid or out of credits")

// rateLimitWait is how long a 429 (tokens-per-minute) stall waits before
// retrying. Free-tier providers like Groq enforce 60s TPM windows; retrying
// sooner just burns another rejection. Overridable in tests.
var rateLimitWait = 61 * time.Second

// LoadConfig reads LLM_* env vars.
func LoadConfig() (Config, error) {
	key := os.Getenv("LLM_API_KEY")
	if key == "" {
		return Config{}, errors.New("LLM_API_KEY is required")
	}
	base := os.Getenv("LLM_API_URL")
	if base == "" {
		return Config{}, errors.New("LLM_API_URL is required")
	}
	model := os.Getenv("LLM_MODEL")
	if model == "" {
		return Config{}, errors.New("LLM_MODEL is required")
	}
	return Config{
		BaseURL:         strings.TrimRight(base, "/"),
		APIKey:          key,
		Model:           model,
		Timeout:         60 * time.Second,
		ReasoningEffort: os.Getenv("LLM_REASONING_EFFORT"),
	}, nil
}

// Usage reports token consumption for one call (PRD v3.1: cost metrics are
// first-class; e2e prints tokens, not just fetch calls).
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
}

// Message is one chat message.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Client talks to any OpenAI-compatible /chat/completions endpoint.
type Client struct {
	cfg   Config
	http  *http.Client
	Usage func(Usage) // optional sink; called after every successful call
}

// New builds a client.
func New(cfg Config) *Client {
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}}
}

type wireRequest struct {
	Model           string    `json:"model"`
	Messages        []Message `json:"messages"`
	Temperature     float64   `json:"temperature"`
	MaxTokens       int       `json:"max_tokens"`
	JSONMode        bool      `json:"-"`
	ReasoningEffort string    `json:"-"`
}

type wireResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// APIError is a non-2xx LLM response.
type APIError struct {
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("llm: status %d: %s", e.StatusCode, truncate(e.Body, 200))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// isTransientJSONValidationError reports whether an APIError is the provider
// rejecting its OWN sampled output (OpenAI-compatible code
// "json_validate_failed", observed on Groq gpt-oss-20b). It is not a malformed
// request: the identical payload succeeds on resample — a common cause is a
// reasoning model burning the completion budget on hidden reasoning and
// returning empty/unparseable content (Groq then reports an empty
// failed_generation). Treating it as a permanent 4xx kills otherwise-fine
// runs; resampling usually succeeds, and widening max_tokens reduces it.
func isTransientJSONValidationError(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest {
		return false
	}
	return strings.Contains(apiErr.Body, "json_validate_failed")
}

// CompleteJSON sends the messages and returns the model's content parsed as
// JSON. When the provider honors JSON mode the response is clean; otherwise
// the first JSON object is extracted from the text (reasoning models pad
// output with prose, and .env documents that gpt-oss reasoning eats budget).
func (c *Client) CompleteJSON(ctx context.Context, system, user string, maxTokens int) (json.RawMessage, Usage, error) {
	req := wireRequest{
		Model: c.cfg.Model,
		Messages: []Message{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Temperature:     0.2,
		MaxTokens:       maxTokens,
		JSONMode:        true,
		ReasoningEffort: c.cfg.ReasoningEffort,
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ { // PRD §8: LLM retries 3 attempts
		if attempt > 0 {
			delay := time.Duration(1<<uint(attempt-1)) * 750 * time.Millisecond
			select {
			case <-ctx.Done():
				return nil, Usage{}, ctx.Err()
			case <-time.After(delay):
			}
		}

		raw, usage, err := c.doOnce(ctx, req)
		if err != nil {
			var apiErr *APIError
			if errors.Is(err, ErrUnauthorized) {
				return nil, usage, err // dead key: never retry
			}
			if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusTooManyRequests {
				// 429 = tokens-per-minute window exhausted (Groq free tier:
				// 8000 TPM). Wait out the window once, then retry; a second
				// 429 means the prompt itself won't fit — give up.
				if attempt == 0 {
					select {
					case <-ctx.Done():
						return nil, usage, ctx.Err()
					case <-time.After(rateLimitWait):
					}
					lastErr = err
					continue
				}
				return nil, usage, fmt.Errorf("llm: rate limit persists after cooldown (prompt likely exceeds the window): %w", err)
			}
			if isTransientJSONValidationError(err) {
				// Provider rejected its own output: resample, don't fail the run.
				lastErr = err
				continue
			}
			if errors.As(err, &apiErr) && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 {
				return nil, usage, err // our request is wrong; retrying won't fix it
			}
			lastErr = err
			continue
		}

		parsed, perr := extractJSON(raw)
		if perr != nil {
			lastErr = fmt.Errorf("llm: no JSON object in response: %w", perr)
			continue
		}
		if c.Usage != nil {
			c.Usage(usage)
		}
		return parsed, usage, nil
	}
	return nil, Usage{}, lastErr
}

func (c *Client) doOnce(ctx context.Context, req wireRequest) (string, Usage, error) {
	blob, err := json.Marshal(map[string]any{
		"model":       req.Model,
		"messages":    req.Messages,
		"temperature": req.Temperature,
		"max_tokens":  req.MaxTokens,
	})
	if err == nil && req.JSONMode {
		// JSON mode must actually be sent — without response_format,
		// reasoning models return prose (or empty content) and JSON
		// extraction fails downstream.
		blob, err = json.Marshal(map[string]any{
			"model":           req.Model,
			"messages":        req.Messages,
			"temperature":     req.Temperature,
			"max_tokens":      req.MaxTokens,
			"response_format": map[string]string{"type": "json_object"},
		})
	}
	if err == nil && req.ReasoningEffort != "" {
		var m map[string]any
		if json.Unmarshal(blob, &m) == nil {
			m["reasoning_effort"] = req.ReasoningEffort
			blob, _ = json.Marshal(m)
		}
	}
	if err != nil {
		return "", Usage{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.cfg.BaseURL+"/chat/completions", bytes.NewReader(blob))
	if err != nil {
		return "", Usage{}, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return "", Usage{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", Usage{}, fmt.Errorf("llm: read body: %w", err)
	}

	if resp.StatusCode == http.StatusUnauthorized {
		return "", Usage{}, ErrUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", Usage{}, &APIError{StatusCode: resp.StatusCode, Body: string(body)}
	}

	var wire wireResponse
	if err := json.Unmarshal(body, &wire); err != nil {
		return "", Usage{}, fmt.Errorf("llm: decode: %w", err)
	}
	if wire.Error != nil && wire.Error.Message != "" {
		return "", Usage{}, &APIError{StatusCode: resp.StatusCode, Body: wire.Error.Message}
	}
	if len(wire.Choices) == 0 {
		return "", Usage{}, errors.New("llm: empty choices (completion budget exhausted?)")
	}
	usage := Usage{
		PromptTokens:     wire.Usage.PromptTokens,
		CompletionTokens: wire.Usage.CompletionTokens,
		TotalTokens:      wire.Usage.TotalTokens,
	}
	return wire.Choices[0].Message.Content, usage, nil
}

// extractJSON pulls the first balanced JSON object out of a response body.
func extractJSON(s string) (json.RawMessage, error) {
	start := strings.Index(s, "{")
	if start < 0 {
		return nil, errors.New("no opening brace")
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		ch := s[i]
		if escaped {
			escaped = false
			continue
		}
		switch {
		case ch == '\\' && inString:
			escaped = true
		case ch == '"':
			inString = !inString
		case inString:
			// inside a string, ignore braces
		case ch == '{':
			depth++
		case ch == '}':
			depth--
			if depth == 0 {
				candidate := json.RawMessage(s[start : i+1])
				if json.Valid(candidate) {
					return candidate, nil
				}
				return nil, errors.New("unterminated or invalid JSON object")
			}
		}
	}
	return nil, errors.New("unterminated JSON object")
}
