import { auth, currentUser } from "@clerk/nextjs/server";
import { NextResponse } from "next/server";
import type { NextRequest } from "next/server";

/**
 * Server-side proxy to the Go API.
 *
 * The browser never talks to the Go API directly. This route handler is the
 * only caller: it reads the Clerk session server-side, injects trusted
 * identity headers plus the shared secret, and forwards to the backend.
 *
 * - POST /api/v1/validations      → POST {API_URL}/v1/validations
 * - GET  /api/v1/dashboard/...    → GET  {API_URL}/v1/dashboard/...
 *
 * Body streaming: for JSON bodies we re-send the raw bytes — no size limits
 * are enforced here because the Go backend validates payloads.
 */

const API_URL = ("https://grabistack-v3.onrender.com").replace(
  /\/$/,
  ""
);

// Server-only shared secret — never NEXT_PUBLIC_*, never shipped to the client.
const API_SHARED_SECRET = process.env.API_SHARED_SECRET ?? "";

// Hop-by-hop headers that must not be forwarded. "content-encoding" is in
// this set on purpose: the upstream transport (undici in the Next server)
// transparently decompresses gzip/br bodies before we read them, but keeps
// the header on the response. Forwarding it alongside the DECODED bytes makes
// the browser attempt to gunzip plain JSON and fail with
// net::ERR_CONTENT_DECODING_FAILED — which the client then reports as a
// phantom "API unreachable". We pass raw decoded bytes, so the encoding
// header (and content-length, already below) must not travel on.
const HOP_BY_HOP = new Set([
  "connection",
  "keep-alive",
  "transfer-encoding",
  "upgrade",
  "proxy-authenticate",
  "proxy-authorization",
  "te",
  "trailer",
  "host",
  "content-length",
  "content-encoding",
]);

const NO_STORE_HEADERS: Record<string, string> = {
  "Cache-Control": "no-store",
};

export async function POST(request: NextRequest, ctx: { params: Promise<{ path: string[] }> }) {
  return proxy(request, ctx);
}

export async function GET(request: NextRequest, ctx: { params: Promise<{ path: string[] }> }) {
  return proxy(request, ctx);
}

async function proxy(request: NextRequest, ctx: { params: Promise<{ path: string[] }> }) {
  const { path } = await ctx.params;
  const url = new URL(request.url);
  const target = `${API_URL}/v1/${(path ?? []).join("/")}${url.search}`;

  // Identity comes from the Clerk session on the server, not from the client.
  // In demo mode (no Clerk keys configured) auth() throws — treat the request
  // as anonymous and forward without identity headers. In live mode auth()
  // never throws for signed-out visitors, so this catch is demo-mode-only.
  let userId: string | null = null;
  let email: string | null = null;
  try {
    userId = (await auth()).userId;
    if (userId) {
      const user = await currentUser();
      email = user?.emailAddresses?.[0]?.emailAddress ?? null;
    }
  } catch {
    // Clerk not configured (demo mode) → anonymous
  }

  // Fresh Headers object: nothing the client sent is forwarded.
  const headers = new Headers();

  if (userId) {
    headers.set("X-User-Id", userId);
    if (email) headers.set("X-User-Email", email);
  }

  // Shared secret gate on the Go side (X-API-Key).
  if (API_SHARED_SECRET) {
    headers.set("X-API-Key", API_SHARED_SECRET);
  }

  // Forward the body, if any.
  let body: ArrayBuffer | undefined;
  if (request.method !== "GET" && request.method !== "HEAD") {
    body = await request.arrayBuffer();
  }

  try {
    const res = await fetch(target, {
      method: request.method,
      headers,
      body,
      cache: "no-store",
      signal: request.signal,
    });

    // Pass the status through; strip hop-by-hop headers.
    const resHeaders = new Headers();
    res.headers.forEach((value, key) => {
      if (!HOP_BY_HOP.has(key.toLowerCase())) {
        resHeaders.set(key, value);
      }
    });
    resHeaders.set("Cache-Control", "no-store");

    const data = await res.arrayBuffer();
    return new NextResponse(data, { status: res.status, headers: resHeaders });
  } catch (err) {
    console.error("[api-proxy] upstream unreachable", target, err);
    return NextResponse.json(
      { error: "API unavailable" },
      { status: 502, headers: NO_STORE_HEADERS }
    );
  }
}

/**
 * IMPORTANT — these notes are intentionally verbose for the next engineer:
 *
 * 1. The Go backend requires X-API-Key == API_SHARED_SECRET (constant-time
 *    compare) before trusting X-User-Id / X-User-Email. If you see 401s from
 *    the backend with "invalid api key", the two env vars are out of sync.
 * 2. Unauthenticated demo traffic has no identity headers; the backend dev
 *    mode (empty API_SHARED_SECRET on the Go side) will still 401 on missing
 *    X-User-Id. Demo mode is expected to short-circuit in lib/api.ts before
 *    any network call happens, so this is a non-issue in practice.
 * 3. If you add new HTTP methods to the Go API surface, add matching exports
 *    here (PUT/PATCH/DELETE) — Next.js route handlers only expose what's
 *    exported.
 */
