// Package billing — Polar.sh webhook receiver (PRD §4.3).
//
// Signatures follow the Standard Webhooks scheme: HMAC-SHA256 over
// "{id}.{timestamp}.{body}", delivered base64 in the webhook-signature
// header as "v1,<sig>". Timestamp tolerance ±5 minutes; replays rejected
// by the webhook_events table.
//
// Polar has TWO secret schemes (docs/integrate/webhooks/delivery):
//   - secrets generated on/after 2026-09-08: the whsec_… string IS the
//     HMAC key (Standard Webhooks);
//   - older secrets: the key is base64(whole whsec_… string) ("Polar
//     HMAC").
//
// Polar's SDKs try both keys; we do the same so either dashboard secret
// verifies.
package billing

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"hash"
	"strconv"
	"strings"
	"time"
)

// Header names per Standard Webhooks.
const (
	HeaderID        = "webhook-id"
	HeaderTimestamp = "webhook-timestamp"
	HeaderSignature = "webhook-signature"
)

// TimestampTolerance is how far a webhook-timestamp may drift from now.
const TimestampTolerance = 5 * time.Minute

// maxSkew note: Polar retries with backoff up to 10 times; beyond the
// tolerance the delivery must be re-signed, which Polar does per attempt.

// ErrInvalidSignature is returned for any verification failure: missing or
// malformed headers, stale timestamps, bad signatures, unknown scheme.
type ErrInvalidSignature struct{ Reason string }

func (e *ErrInvalidSignature) Error() string { return "polar webhook: " + e.Reason }

// VerifyWebhook checks the Standard Webhooks signature of a delivery under
// both Polar secret schemes. now is injectable for tests.
func VerifyWebhook(id, timestamp, signature string, body []byte, secret string, now time.Time) error {
	if id == "" || timestamp == "" || signature == "" {
		return &ErrInvalidSignature{"missing webhook headers"}
	}
	if secret == "" {
		return &ErrInvalidSignature{"POLAR_WEBHOOK_SECRET not configured"}
	}

	tsUnix, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return &ErrInvalidSignature{"malformed timestamp"}
	}
	ts := time.Unix(tsUnix, 0)
	if d := now.Sub(ts); d > TimestampTolerance || d < -TimestampTolerance {
		return &ErrInvalidSignature{fmt.Sprintf("timestamp outside ±%s tolerance", TimestampTolerance)}
	}

	sigs := parseSignatures(signature)
	if len(sigs) == 0 {
		return &ErrInvalidSignature{"no v1 signatures in header"}
	}

	signedPayload := id + "." + timestamp + "." + string(body)

	// Scheme 1: Standard Webhooks — key is the secret string as-is.
	// Scheme 2: legacy Polar HMAC — key is base64 of the whole string.
	keys := [][]byte{[]byte(secret)}
	if b64, err := base64.StdEncoding.EncodeToString([]byte(secret)), error(nil); err == nil {
		keys = append(keys, []byte(b64))
	}

	for _, key := range keys {
		mac := hmac.New(func() hash.Hash { return sha256.New() }, key)
		mac.Write([]byte(signedPayload))
		want := mac.Sum(nil)
		for _, s := range sigs {
			if subtle.ConstantTimeCompare(s, want) == 1 {
				return nil
			}
		}
	}
	return &ErrInvalidSignature{"signature mismatch under both secret schemes"}
}

// parseSignatures extracts the base64 v1 signatures from the header value
// ("v1,<b64> v1,<b64>" — space-separated list, per Standard Webhooks).
func parseSignatures(header string) [][]byte {
	var out [][]byte
	for _, part := range strings.Fields(header) {
		version, sig, ok := strings.Cut(part, ",")
		if !ok || version != "v1" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(sig)
		if err != nil {
			continue
		}
		out = append(out, raw)
	}
	return out
}

// SignWebhook is the test-side counterpart used to build fixtures: returns
// the webhook-signature header value for the given scheme ("std" or
// "legacy").
func SignWebhook(id, timestamp string, body []byte, secret, scheme string) string {
	key := []byte(secret)
	if scheme == "legacy" {
		key = []byte(base64.StdEncoding.EncodeToString([]byte(secret)))
	}
	mac := hmac.New(func() hash.Hash { return sha256.New() }, key)
	mac.Write([]byte(id + "." + timestamp + "." + string(body)))
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
