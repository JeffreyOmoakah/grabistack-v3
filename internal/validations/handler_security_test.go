package validations

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/adapters/postgresql/sqlc"
)

// ---- M-4: pagination bounds ----

func TestDashboard_NonNumericPageIs400(t *testing.T) {
	store := newHandlerStore()
	srv, _ := newTestServer(store, HandlerConfig{FreeDailyLimit: 1})
	defer srv.Close()

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/dashboard/validations?page=two", nil)
	if err != nil {
		t.Fatal(err)
	}
	req = authed(req)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-numeric page: got %d, want 400", res.StatusCode)
	}
}

func TestDashboard_HugePageIsClampedNotNegative(t *testing.T) {
	store := newHandlerStore()
	store.rows["v1"] = sqlc.Validation{ID: "v1", UserID: userID, Status: "completed", Idea: "idea one", CreatedAt: pgTimeNow()}
	srv, _ := newTestServer(store, HandlerConfig{FreeDailyLimit: 1})
	defer srv.Close()

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/dashboard/validations?page=214748364", nil)
	if err != nil {
		t.Fatal(err)
	}
	req = authed(req)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("huge page: got %d, want 200 (clamped)", res.StatusCode)
	}
}

// ---- M-5: no upstream error detail to clients ----

func TestStatus_ErrorDetailIsGenericToClients(t *testing.T) {
	store := newHandlerStore()
	store.rows["val_leak"] = sqlc.Validation{
		ID:     "val_leak",
		UserID: userID,
		Status: StatusFailed,
		Error:  pgText(`scoring failed: Post "https://api.groq.com/openai/v1/chat/completions": 400 bad model "openai/gpt-oss-20b" key sk_live_abc123`),
	}
	srv, _ := newTestServer(store, HandlerConfig{FreeDailyLimit: 1})
	defer srv.Close()

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/validations/val_leak", nil)
	if err != nil {
		t.Fatal(err)
	}
	req = authed(req)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", res.StatusCode)
	}

	var body map[string]any
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), "groq.com") || strings.Contains(string(raw), "sk_live") || strings.Contains(string(raw), "bad model") {
		t.Fatalf("upstream detail leaked to client: %s", raw)
	}
	if body["error"] != "Something went wrong while processing this validation." {
		t.Fatalf("expected generic error message, got: %v", body["error"])
	}
}
