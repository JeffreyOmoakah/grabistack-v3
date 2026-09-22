// Typed API client for the Go backend, with mock fallback (demo mode ONLY).
// Demo mode kicks in when Clerk keys are absent — every page still renders.
//
// IMPORTANT: in live mode (Clerk keys configured) API failures propagate to
// the caller so the UI can show a real error. Fabricating mock rows or fake
// validation IDs in live mode used to make the dashboard show seeded data and
// validations "succeed" with no backend running — that fallback is now
// strictly demo-only.
//
// Auth: the browser calls the same-origin Next.js proxy (/api/v1/*), which
// reads the Clerk session server-side and injects X-User-Id / X-User-Email
// plus the shared secret. The client never sends identity itself.

import {
  mockComparison,
  mockDashboard,
  mockMe,
  mockReport,
  mockStatusCompleted,
} from "./mock-data";
import { isDemoMode } from "./demo-mode";
import type {
  ComparisonRequest,
  ComparisonResponse,
  CreateResponse,
  ListResponse,
  Me,
  PublicReport,
  ValidationStatusResponse,
} from "./types";

// Same-origin proxy route (web/src/app/api/v1/[...path]/route.ts) — client
// components only. Server components have no origin to resolve it against.
const API_URL = "/api/v1";

// Absolute base for server-side fetches: mirrors the proxy's target. The
// public report endpoint needs no identity headers, so server components can
// call the Go API directly.
const SERVER_API_URL = (
  "https://grabistack-v3.onrender.com"
).replace(/\/$/, "");

// 30s: the backend lives on Render's free tier, which spins the service down
// after ~15 min idle. The first request after that cold-boots it and can take
// tens of seconds — a short timeout here turned every cold start into a
// phantom "API unreachable" on the dashboard.
const TIMEOUT_MS = 30000;

// One automatic retry for idempotent GETs when the failure is network-level
// (ApiUnavailableError): covers the tail of a cold start and blips on the
// Render→Next hop. POSTs are never retried — a retry after a slow-but-
// successful request would submit duplicate validations.
const RETRY_DELAY_MS = 2000;

async function withRetry<T>(fn: () => Promise<T>): Promise<T> {
  try {
    return await fn();
  } catch (err) {
    if (!(err instanceof ApiUnavailableError)) throw err;
    await new Promise((resolve) => setTimeout(resolve, RETRY_DELAY_MS));
    return fn();
  }
}

export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.status = status;
  }
}

export class ApiUnavailableError extends Error {}

type FetchOptions = {
  method?: string;
  body?: unknown;
};

async function apiFetch<T>(path: string, opts: FetchOptions = {}): Promise<T> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), TIMEOUT_MS);

  try {
    const res = await fetch(`${API_URL}${path}`, {
      method: opts.method || "GET",
      headers: opts.body !== undefined ? { "Content-Type": "application/json" } : undefined,
      body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
      signal: controller.signal,
      cache: "no-store",
    });

    if (!res.ok) {
      let message = `Request failed (${res.status})`;
      try {
        const data = (await res.json()) as { error?: string };
        if (data?.error) message = data.error;
      } catch {
        // non-JSON error body
      }
      throw new ApiError(message, res.status);
    }

    return (await res.json()) as T;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    // Network failure / timeout / DNS
    throw new ApiUnavailableError(`API unreachable at ${API_URL}`);
  } finally {
    clearTimeout(timer);
  }
}

// ---- Endpoints ----

export async function getMe(): Promise<Me> {
  try {
    return await withRetry(() => apiFetch<Me>("/me"));
  } catch (err) {
    if (isDemoMode()) return mockMe;
    throw err;
  }
}

export async function createValidation(idea: string, context: string): Promise<CreateResponse> {
  try {
    return await apiFetch<CreateResponse>("/validations", {
      method: "POST",
      body: { idea, context },
    });
  } catch (err) {
    // Demo-only: simulate an accepted validation when no backend exists.
    // In live mode an unreachable API must surface, never fake success.
    if (isDemoMode()) {
      const id = `val_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`;
      return { id, status: "pending", report_url: `/reports/${id}`, eta_seconds: 8 };
    }
    throw err;
  }
}

export async function getValidationStatus(id: string): Promise<ValidationStatusResponse> {
  try {
    return await withRetry(() => apiFetch<ValidationStatusResponse>(`/validations/${id}`));
  } catch (err) {
    if (isDemoMode()) return simulateStatus(id);
    throw err;
  }
}

export async function getDashboard(page = 1): Promise<ListResponse> {
  try {
    return await withRetry(() =>
      apiFetch<ListResponse>(`/dashboard/validations?page=${page}`)
    );
  } catch (err) {
    // Demo-only: the seeded example list. Live mode must show the real
    // dashboard — or a real error — never someone else's (fake) data.
    if (isDemoMode()) return page === 1 ? mockDashboard : emptyPage(page);
    throw err;
  }
}

export async function getPublicReport(id: string): Promise<PublicReport> {
  // The val_demo* namespace is the public, seeded showcase report. It is
  // served identically in every mode, for every visitor, with no session
  // and no database row: it is marketing content that happens to be a
  // real captured report. Private reports live in their own id namespace;
  // nothing user-specific is reachable through this branch.
  if (id === mockReport.validation_id || id.startsWith("val_demo")) {
    return { ...mockReport, validation_id: id };
  }

  // Demo mode keeps the mock report so the marketing flow still works.
  if (isDemoMode()) {
    return { ...mockReport, validation_id: id };
  }

  if (typeof window === "undefined") {
    // Server component path: a relative URL would throw here (no origin),
    // which previously triggered the mock fallback — showing demo data on a
    // real report URL. Fetch the Go API directly and let errors propagate so
    // missing/incomplete validations render a 404 instead of fake content.
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), TIMEOUT_MS);
    try {
      const res = await fetch(
        `${SERVER_API_URL}/v1/validations/${id}/report`,
        { cache: "no-store", signal: controller.signal }
      );
      if (!res.ok) {
        let message = `Request failed (${res.status})`;
        try {
          const data = (await res.json()) as { error?: string };
          if (data?.error) message = data.error;
        } catch {
          // non-JSON error body
        }
        throw new ApiError(message, res.status);
      }
      return (await res.json()) as PublicReport;
    } catch (err) {
      if (err instanceof ApiError) throw err;
      throw new ApiUnavailableError(`API unreachable at ${SERVER_API_URL}`);
    } finally {
      clearTimeout(timer);
    }
  }

  // Client path: same-origin proxy as usual. GET is idempotent → retryable.
  return withRetry(() => apiFetch<PublicReport>(`/validations/${id}/report`));
}

export async function createComparison(req: ComparisonRequest): Promise<ComparisonResponse> {
  try {
    return await apiFetch<ComparisonResponse>("/compare", {
      method: "POST",
      body: req,
    });
  } catch (err) {
    if (isDemoMode()) {
      return { ...mockComparison, id: `cmp_${req.validation_a_id}_${req.validation_b_id}` };
    }
    throw err;
  }
}

// ---- Helpers ----

function emptyPage(page: number): ListResponse {
  return {
    validations: [],
    total: 0,
    page,
    per_page: 20,
    total_pages: 1,
  };
}

// Simulated pipeline for demo mode ONLY (never called in live mode).
const SIM_STEP_MS = 1500;
const SIM_STEPS = [
  "expanding_queries",
  "resolving_communities",
  "fetching_evidence",
  "scoring",
  "generating_report",
] as const;

function simulateStatus(id: string): ValidationStatusResponse {
  const match = /^val_(\d+)_/.exec(id);
  if (!match) {
    return { ...mockStatusCompleted, id };
  }
  const elapsed = Date.now() - Number(match[1]);
  const stepIndex = Math.min(Math.floor(elapsed / SIM_STEP_MS), SIM_STEPS.length);
  if (stepIndex >= SIM_STEPS.length) {
    return {
      id,
      status: "completed",
      step: "complete",
      created_at: new Date(Number(match[1])).toISOString(),
    };
  }
  return {
    id,
    status: "processing",
    step: SIM_STEPS[stepIndex],
    created_at: new Date(Number(match[1])).toISOString(),
  };
}
