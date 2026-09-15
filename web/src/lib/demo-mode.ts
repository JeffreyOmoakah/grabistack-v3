// Single source of truth for demo mode.
//
// Demo mode = no Clerk publishable key configured: auth is disabled and pages
// render with mock data (lib/mock-data.ts). NEXT_PUBLIC_* vars are inlined at
// build time, so this module is safe to import from client components, server
// components, and the proxy (middleware) alike.

export const CLERK_PUBLISHABLE_KEY = process.env.NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY;

export function isDemoMode(): boolean {
  return !CLERK_PUBLISHABLE_KEY;
}
