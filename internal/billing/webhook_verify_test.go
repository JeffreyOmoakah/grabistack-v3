package billing

import (
	"strings"
	"testing"
	"time"
)

const testSecret = "whsec_testsecret123"

// fixture builds a signed delivery at a fixed instant.
func fixture(t *testing.T, scheme string, signedAt time.Time) (id, ts, sig string, body []byte) {
	t.Helper()
	body = []byte(`{"type":"subscription.created","data":{}}`)
	id = "evt_test_0001"
	ts = itoa(signedAt.Unix())
	sig = SignWebhook(id, ts, body, testSecret, scheme)
	return id, ts, sig, body
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func TestVerifyWebhook_StandardScheme(t *testing.T) {
	now := time.Unix(1757900000, 0).UTC()
	id, ts, sig, body := fixture(t, "std", now)
	if err := VerifyWebhook(id, ts, sig, body, testSecret, now); err != nil {
		t.Fatalf("standard scheme must verify: %v", err)
	}
}

func TestVerifyWebhook_LegacyScheme(t *testing.T) {
	now := time.Unix(1757900000, 0).UTC()
	id, ts, sig, body := fixture(t, "legacy", now)
	if err := VerifyWebhook(id, ts, sig, body, testSecret, now); err != nil {
		t.Fatalf("legacy Polar HMAC must verify: %v", err)
	}
}

func TestVerifyWebhook_TamperedBody(t *testing.T) {
	now := time.Unix(1757900000, 0).UTC()
	_, ts, sig, body := fixture(t, "std", now)
	tampered := append([]byte{}, body...)
	tampered = append(tampered, ' ')
	if err := VerifyWebhook("evt_x", ts, sig, tampered, testSecret, now); err == nil {
		t.Fatal("tampered body must fail")
	}
}

func TestVerifyWebhook_WrongSecret(t *testing.T) {
	now := time.Unix(1757900000, 0).UTC()
	id, ts, sig, body := fixture(t, "std", now)
	if err := VerifyWebhook(id, ts, sig, body, "whsec_other", now); err == nil {
		t.Fatal("wrong secret must fail")
	}
}

func TestVerifyWebhook_StaleTimestamp(t *testing.T) {
	now := time.Unix(1757900000, 0).UTC()
	id, _, _, body := fixture(t, "std", now)
	old := now.Add(-11 * time.Minute)
	ts := itoa(old.Unix())
	sig := SignWebhook(id, ts, body, testSecret, "std")
	err := VerifyWebhook(id, ts, sig, body, testSecret, now)
	if err == nil || !strings.Contains(err.Error(), "tolerance") {
		t.Fatalf("stale timestamp must fail with tolerance reason, got %v", err)
	}
}

func TestVerifyWebhook_MissingHeaders(t *testing.T) {
	now := time.Unix(1757900000, 0)
	if err := VerifyWebhook("", "1757900000", "v1,abc", []byte("{}"), testSecret, now); err == nil {
		t.Fatal("missing id must fail")
	}
	if err := VerifyWebhook("e", "", "v1,abc", []byte("{}"), testSecret, now); err == nil {
		t.Fatal("missing timestamp must fail")
	}
	if err := VerifyWebhook("e", "1757900000", "", []byte("{}"), testSecret, now); err == nil {
		t.Fatal("missing signature must fail")
	}
}

func TestVerifyWebhook_MalformedSignatureHeader(t *testing.T) {
	now := time.Unix(1757900000, 0).UTC()
	id, ts, sig, body := fixture(t, "std", now)
	if err := VerifyWebhook(id, ts, "not-a-signature", body, testSecret, now); err == nil {
		t.Fatal("garbage signature header must fail")
	}
	v2 := "v2," + strings.TrimPrefix(sig, "v1,")
	if err := VerifyWebhook(id, ts, v2, body, testSecret, now); err == nil {
		t.Fatal("unknown version must fail")
	}
}
