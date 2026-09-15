package validations

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/JeffreyOmoakah/grabistack-v3/internal/adapters/postgresql/sqlc"
	"github.com/JeffreyOmoakah/grabistack-v3/internal/auth"
)

// sqlcValidation aliases the generated row type used in summaries.
type sqlcValidation = sqlc.Validation

// demandRank orders the demand-signal ladder (higher wins).
var demandRank = map[string]int{
	"Strong":   4,
	"Moderate": 3,
	"Weak":     2,
	"Limited":  1,
}

// comparisonSummary matches web/src/lib/types.ts ValidationSummary.
type comparisonSummary struct {
	ID            string `json:"id"`
	Idea          string `json:"idea"`
	DemandSignal  string `json:"demand_signal"`
	Verdict       string `json:"verdict"`
	TotalScored   int    `json:"total_scored"`
	SpendingCount int    `json:"spending_count"`
	PainCount     int    `json:"pain_count"`
}

// comparisonDiff matches web/src/lib/types.ts ComparisonDiff. Axis winners
// carry the literal "validation_a" / "validation_b" (the frontend mock's
// contract), "tie" when equal.
type comparisonDiff struct {
	StrongerDemand string `json:"stronger_demand"`
	MoreSpending   string `json:"more_spending"`
	MorePain       string `json:"more_pain"`
	OverallWinner  string `json:"overall_winner"`
	Summary        string `json:"summary"`
}

// comparisonResponse matches web/src/lib/types.ts ComparisonResponse.
type comparisonResponse struct {
	ID          string            `json:"id"`
	ValidationA comparisonSummary `json:"validation_a"`
	ValidationB comparisonSummary `json:"validation_b"`
	Diff        comparisonDiff    `json:"diff"`
	Status      string            `json:"status"`
	CreatedAt   string            `json:"created_at"`
}

// summarizeValidation projects a stored row + summary doc onto the
// ValidationSummary shape.
func summarizeValidation(row sqlcValidation, doc *Summary) comparisonSummary {
	cs := comparisonSummary{
		ID:           row.ID,
		Idea:         row.Idea,
		DemandSignal: doc.DemandSignal,
		Verdict:      doc.Verdict,
		TotalScored:  doc.TotalDiscussions,
	}
	for _, c := range doc.EvidenceClusters {
		switch c.Category {
		case CatSpending:
			cs.SpendingCount += c.Count
		case CatPain:
			cs.PainCount += c.Count
		}
	}
	return cs
}

// buildDiff computes the axis winners and a deterministic plain-language
// summary. No LLM: the axes are already structured evidence.
func buildDiff(a, b comparisonSummary) comparisonDiff {
	pick := func(av, bv int) string {
		switch {
		case av > bv:
			return "validation_a"
		case bv > av:
			return "validation_b"
		default:
			return "tie"
		}
	}

	diff := comparisonDiff{
		StrongerDemand: pick(demandRank[a.DemandSignal], demandRank[b.DemandSignal]),
		MoreSpending:   pick(a.SpendingCount, b.SpendingCount),
		MorePain:       pick(a.PainCount, b.PainCount),
	}

	// Overall winner: demand first, then spending (PRD §4.6: demand and
	// spending are the money signals), then pain, then total volume.
	switch {
	case diff.StrongerDemand == "validation_a" && diff.StrongerDemand != "tie":
		diff.OverallWinner = "validation_a"
	case diff.StrongerDemand == "validation_b" && diff.StrongerDemand != "tie":
		diff.OverallWinner = "validation_b"
	case diff.MoreSpending != "tie":
		diff.OverallWinner = diff.MoreSpending
	case diff.MorePain != "tie":
		diff.OverallWinner = diff.MorePain
	default:
		if a.TotalScored >= b.TotalScored {
			diff.OverallWinner = "validation_a"
		} else {
			diff.OverallWinner = "validation_b"
		}
	}

	diff.Summary = diffNarrative(a, b, diff)
	return diff
}

// diffNarrative renders the comparison summary line from the computed
// axes (deterministic; no LLM in the loop).
func diffNarrative(a, b comparisonSummary, d comparisonDiff) string {
	winner := a
	winnerLabel := "validation_a"
	loser := b
	if d.OverallWinner == "validation_b" {
		winner, winnerLabel = b, "validation_b"
		loser = a
	}

	var axes []string
	if d.StrongerDemand != "tie" {
		axes = append(axes, fmt.Sprintf("%s shows the stronger demand signal (%s vs %s)", winnerLabel, winner.DemandSignal, loser.DemandSignal))
	}
	if d.MoreSpending != "tie" && winner.SpendingCount > 0 {
		axes = append(axes, fmt.Sprintf("%s the spending evidence (%d vs %d)", ratio(winner.SpendingCount, loser.SpendingCount), winner.SpendingCount, loser.SpendingCount))
	}
	if d.MorePain != "tie" && winner.PainCount > 0 {
		axes = append(axes, fmt.Sprintf("%s the pain volume (%d vs %d)", ratio(winner.PainCount, loser.PainCount), winner.PainCount, loser.PainCount))
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%q (%s) leads", winner.Idea, winnerLabel))
	if len(axes) == 0 {
		sb.WriteString(" in a near tie — the signals are very close across demand, spending, and pain.")
		return sb.String()
	}
	sb.WriteString(": ")
	sb.WriteString(strings.Join(axes, "; "))
	sb.WriteString(".")
	if winner.TotalScored > 0 && loser.TotalScored > 0 {
		sb.WriteString(fmt.Sprintf(" Scored discussion volume: %d vs %d.", winner.TotalScored, loser.TotalScored))
	}
	return sb.String()
}

// ratio formats a/b as a rounded multiplier (>=1), min "1x".
func ratio(a, b int) string {
	if b <= 0 {
		return fmt.Sprintf("%dx", a)
	}
	r := float64(a) / float64(b)
	switch {
	case r >= 10:
		return fmt.Sprintf("%.0fx", r)
	case r >= 1:
		return fmt.Sprintf("%.1fx", r)
	default:
		return "1x"
	}
}

// compare handles POST /v1/compare. Both validations must be completed and
// owned by the caller (foreign → 404, incomplete → 409, per INV-10).
func (h *Handlers) compare(w http.ResponseWriter, r *http.Request) {
	user := auth.FromContext(r.Context())
	if user == nil {
		writeErr(w, http.StatusUnauthorized, "unauthenticated")
		return
	}

	var req struct {
		ValidationAID string `json:"validation_a_id"`
		ValidationBID string `json:"validation_b_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	req.ValidationAID = strings.TrimSpace(req.ValidationAID)
	req.ValidationBID = strings.TrimSpace(req.ValidationBID)
	if req.ValidationAID == "" || req.ValidationBID == "" {
		writeErr(w, http.StatusBadRequest, "validation_a_id and validation_b_id are required")
		return
	}
	if req.ValidationAID == req.ValidationBID {
		writeErr(w, http.StatusBadRequest, "cannot compare a validation with itself")
		return
	}

	rows, err := h.store.ListCompletedByIDs(r.Context(), []string{req.ValidationAID, req.ValidationBID})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "lookup failed")
		return
	}
	byID := map[string]sqlcValidation{}
	for _, row := range rows {
		byID[row.ID] = row
	}

	// Distinguish foreign (404) from incomplete (409).
	for _, id := range []string{req.ValidationAID, req.ValidationBID} {
		if _, ok := byID[id]; ok {
			continue
		}
		if _, err := h.store.GetValidation(r.Context(), id, user.ID); err != nil {
			if errors.Is(err, ErrNotFound) {
				writeErr(w, http.StatusNotFound, "validation not found")
				return
			}
			writeErr(w, http.StatusInternalServerError, "lookup failed")
			return
		}
		// Exists and owned, but not completed with a summary.
		writeErr(w, http.StatusConflict, "only completed validations can be compared")
		return
	}

	aRow, bRow := byID[req.ValidationAID], byID[req.ValidationBID]
	var aDoc, bDoc Summary
	if err := json.Unmarshal(aRow.Summary, &aDoc); err != nil || aDoc.TotalDiscussions == 0 && aDoc.Idea == "" {
		writeErr(w, http.StatusConflict, "validation a has no comparable report")
		return
	}
	if err := json.Unmarshal(bRow.Summary, &bDoc); err != nil || bDoc.TotalDiscussions == 0 && bDoc.Idea == "" {
		writeErr(w, http.StatusConflict, "validation b has no comparable report")
		return
	}

	sumA := summarizeValidation(aRow, &aDoc)
	sumB := summarizeValidation(bRow, &bDoc)
	diff := buildDiff(sumA, sumB)

	cmp, err := h.store.InsertComparison(r.Context(), user.ID, aRow.ID, bRow.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "could not save comparison")
		return
	}

	resp := comparisonResponse{
		ID:          cmp.ID,
		ValidationA: sumA,
		ValidationB: sumB,
		Diff:        diff,
		Status:      "completed",
		CreatedAt:   cmp.CreatedAt.Time.UTC().Format(time.RFC3339),
	}
	writeJSON(w, http.StatusOK, resp)
}
