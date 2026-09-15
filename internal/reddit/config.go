package reddit

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config configures the FetchLayer client. It comes from env (PRD §5 env block).
type Config struct {
	APIKey   string        // FETCHLAYER_API_KEY (ss-...)
	BaseURL  string        // FETCHLAYER_BASE_URL
	Timeout  time.Duration // FETCHLAYER_TIMEOUT
	MaxRetry int           // fixed at 2 attempts for 5xx/timeouts (PRD §8)
}

// LoadConfig builds a Config from the environment.
func LoadConfig() (Config, error) {
	key := os.Getenv("FETCHLAYER_API_KEY")
	if key == "" {
		return Config{}, fmt.Errorf("FETCHLAYER_API_KEY is required")
	}

	base := os.Getenv("FETCHLAYER_BASE_URL")
	if base == "" {
		base = "https://api.fetchlayer.dev/reddit"
	}

	timeout := 20 * time.Second
	if raw := os.Getenv("FETCHLAYER_TIMEOUT"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return Config{}, fmt.Errorf("invalid FETCHLAYER_TIMEOUT %q: %w", raw, err)
		}
		timeout = d
	}

	return Config{
		APIKey:   key,
		BaseURL:  base,
		Timeout:  timeout,
		MaxRetry: 2,
	}, nil
}

// envInt reads an optional integer env var with a default. Unused today;
// FETCHLAYER_CONCURRENCY belongs to the Phase 2 worker pool, not the client.
func envInt(name string, def int) int {
	raw := os.Getenv(name)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}
