package validations

import (
	"fmt"
	"strings"
)

// Phase 0 spike finding: a literal-idea comment query returns 0 items while
// broad keyword terms return evidence. The expansion prompt is written to
// force broad keywords, never literal idea phrasing.
const queryExpansionSystem = `You expand SaaS ideas into Reddit search inputs.
Return ONLY a JSON object with this shape:
{"queries": ["..."], "candidate_subreddits": ["..."]}
Rules:
- "queries": 6 to 10 SHORT broad keyword phrases (2-5 words) a real person
  might use when complaining or asking about the problem. Name the problem,
  tool category, or emotion ("bookkeeping too expensive", "quickbooks
  alternative", "invoicing manually"). NEVER quote the idea verbatim.
  NEVER include the words "reddit", "subreddit", or "SaaS".
- "candidate_subreddits": 8 to 15 plausible subreddit names WITHOUT the r/
  prefix, lowercase, where the target users hang out. They will be verified
  against real communities later, so guesses are fine.
- No commentary, no markdown fences, JSON only.`

func queryExpansionUser(idea, context string) string {
	if strings.TrimSpace(context) == "" {
		return "Idea: " + idea
	}
	return "Idea: " + idea + "\nContext: " + context
}

const scoringSystem = `You score Reddit comments for relevance to a SaaS idea's problem.
For EVERY input comment return an entry:
{"results": [{"id": "<given id>", "score": <1-5>, "category": "<pain|request|spending|awareness>"}]}
Scoring: 5 = explicitly describes the problem or pays for a solution;
4 = clearly related frustration or tool request; 3 = partially related;
2 = tangential; 1 = unrelated or spam.
Categories: spending = mentions paying a price; pain = complains about the
problem; request = asks for a tool or alternative; awareness = knows a
solution but has an objection. Only one category each. Output JSON only.`

func scoringUser(idea string, batch []ScoredComment) string {
	var b strings.Builder
	b.WriteString("Idea: " + idea + "\n\nComments:\n")
	for _, c := range batch {
		body := strings.Join(strings.Fields(c.Body), " ")
		if len(body) > 300 {
			body = body[:300]
		}
		fmt.Fprintf(&b, "%s | r/%s | score %d | %s\n", c.ID, c.Subreddit, c.Score, body)
	}
	return b.String()
}

const summarySystem = `You analyze evidence clusters about a SaaS idea and write the report.
Return ONLY a JSON object:
{"demand_signal": "Strong|Moderate|Limited|Niche",
 "verdict": "one short sentence: worth investigating / niche / market exists / limited signal",
 "ai_summary": "4-6 sentence narrative of the pattern in the evidence",
 "key_findings": ["2-4 short findings"],
 "pain_points": ["0-4 short quotes or paraphrases"],
 "spending_evidence": ["0-4 short mentions of money people already pay"]}
Rules: report what the evidence shows, nothing invented. If evidence is
thin, say so plainly and choose "Limited" or "Niche". Raw evidence comes
first; you are the narrative, not the score. JSON only.`

func summaryUser(idea string, clusters []EvidenceCluster, total int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Idea: %s\nScored relevant comments: %d\n\n", idea, total)
	for _, cl := range clusters {
		fmt.Fprintf(&b, "## %s (%d comments)\n", cl.Label, cl.Count)
		for i, c := range cl.Comments {
			if i >= 6 {
				break
			}
			body := strings.Join(strings.Fields(c.Body), " ")
			if len(body) > 220 {
				body = body[:220]
			}
			fmt.Fprintf(&b, "- (r/%s, score %d) %s\n", c.Subreddit, c.Score, body)
		}
	}
	return b.String()
}
