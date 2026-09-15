// Types mirroring the Go backend contract (internal/*/types.go).
// Keep these in sync with the Go structs when the API changes.

// ---- Shared enums ----

export type ValidationStatusValue =
  | "pending"
  | "processing"
  | "completed"
  | "failed";

export type PipelineStep =
  | "expanding_queries"
  | "resolving_communities"
  | "fetching_evidence"
  | "scoring"
  | "generating_report"
  | "complete";

export const PIPELINE_STEPS: { key: PipelineStep; label: string; blurb: string }[] = [
  {
    key: "expanding_queries",
    label: "Expanding your idea",
    blurb: "Turning your idea into search queries and target subreddits",
  },
  {
    key: "resolving_communities",
    label: "Finding subreddits",
    blurb: "Matching your idea to real Reddit communities",
  },
  {
    key: "fetching_evidence",
    label: "Fetching Reddit",
    blurb: "Pulling posts and comments across hundreds of communities",
  },
  {
    key: "scoring",
    label: "Scoring evidence",
    blurb: "Rating every comment for relevance to your problem",
  },
  {
    key: "generating_report",
    label: "Generating report",
    blurb: "Clustering the evidence into a narrative",
  },
  { key: "complete", label: "Done", blurb: "Your report is ready" },
];

export type DemandSignal = "Strong" | "Moderate" | "Limited" | "Niche";

export type EvidenceCategory = "pain" | "request" | "spending" | "awareness";

export const CATEGORY_META: Record<
  EvidenceCategory,
  { label: string; description: string; tile: string }
> = {
  pain: {
    label: "Pain",
    description: "“I hate doing this manually”",
    tile: "bg-mint-green",
  },
  request: {
    label: "Request",
    description: "“Is there a tool for X?”",
    tile: "bg-soft-violet",
  },
  spending: {
    label: "Spending",
    description: "“I pay $X/mo for this”",
    tile: "bg-canary-yellow",
  },
  awareness: {
    label: "Awareness",
    description: "“I know about X but…”",
    tile: "bg-petal-pink",
  },
};

export type SubscriptionTier = "free" | "pro" | "team";

export const FREE_DAILY_LIMIT = 1;

// ---- Auth (GET /v1/me) ----

// Mirrors the Go auth.Handler response exactly: id is the internal users.id
// resolved by the backend's user-sync middleware.
export interface Me {
  id: string;
  email: string;
}

// ---- Validations ----

export interface CreateResponse {
  id: string;
  status: string;
  report_url: string;
  eta_seconds: number;
}

export interface ValidationStatusResponse {
  id: string;
  status: ValidationStatusValue;
  step?: string;
  error?: string;
  result?: unknown;
  summary?: unknown;
  created_at: string;
}

// ---- Dashboard (GET /v1/dashboard/validations) ----

export interface ValidationListItem {
  id: string;
  idea: string;
  status: ValidationStatusValue;
  demand_signal?: string;
  report_url: string;
  created_at: string;
}

export interface ListResponse {
  validations: ValidationListItem[];
  total: number;
  page: number;
  per_page: number;
  total_pages: number;
}

// ---- Public report (GET /v1/validations/{id}/report) ----

export interface PublicReport {
  validation_id: string;
  idea: string;
  demand_signal: string;
  total_discussions: number;
  evidence_clusters: EvidenceCluster[];
  ai_summary: string;
  verdict: string;
  key_findings: string[];
  spending_evidence: string[];
  pain_points: string[];
  created_at: string;
}

export interface EvidenceCluster {
  category: EvidenceCategory;
  label: string;
  count: number;
  comments: EvidenceComment[];
}

export interface EvidenceComment {
  body: string;
  author: string;
  subreddit: string;
  permalink: string;
  score: number;
}

// ---- Compare (POST /v1/compare) ----

export interface ComparisonRequest {
  validation_a_id: string;
  validation_b_id: string;
}

export interface ValidationSummary {
  id: string;
  idea: string;
  demand_signal: string;
  verdict: string;
  total_scored: number;
  spending_count: number;
  pain_count: number;
}

export interface ComparisonDiff {
  stronger_demand: string;
  more_spending: string;
  more_pain: string;
  overall_winner: string;
  summary: string;
}

export interface ComparisonResponse {
  id: string;
  validation_a: ValidationSummary;
  validation_b: ValidationSummary;
  diff: ComparisonDiff;
  status: string;
  created_at: string;
}
