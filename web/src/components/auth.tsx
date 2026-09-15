"use client";

import { ClerkProvider } from "@clerk/nextjs";
import { isDemoMode } from "@/lib/demo-mode";

/**
 * Renders Clerk's provider when keys are configured; passes through otherwise
 * (demo mode). All API identity handling lives server-side in the /api/v1
 * proxy — this layer exists purely so Clerk hooks (<SignedIn>, <UserButton>,
 * useUser) work anywhere in the tree.
 */
export function ApiAuthLayer({ children }: { children: React.ReactNode }) {
  if (isDemoMode()) {
    return <>{children}</>;
  }
  return <ClerkProvider>{children}</ClerkProvider>;
}
