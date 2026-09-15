import { clerkMiddleware, createRouteMatcher } from "@clerk/nextjs/server";
import { CLERK_PUBLISHABLE_KEY } from "@/lib/demo-mode";
import { NextResponse } from "next/server";
import type { NextRequest } from "next/server";

const isProtected = createRouteMatcher([
  "/dashboard(.*)",
  "/new",
  "/validations(.*)",
  // /compare is intentionally PUBLIC (product decision): the page shows
  // seeded example comparisons to signed-out visitors and the live tool to
  // signed-in ones. The Go API still enforces auth on POST /v1/compare and
  // every other private endpoint server-side — this matcher only decides
  // whether the Next.js layer redirects to sign-in.
]);

export default CLERK_PUBLISHABLE_KEY
  ? clerkMiddleware(async (auth, req) => {
      if (isProtected(req)) {
        await auth.protect();
      }
    })
  : function demoModeProxy(_req: NextRequest) {
      // Demo mode: no Clerk keys, nothing to protect
      return NextResponse.next();
    };

export const config = {
  matcher: [
    // Skip Next.js internals and static files
    "/((?!_next|[^?]*\\.(?:html?|css|js(?!on)|jpe?g|webp|png|gif|svg|ttf|woff2?|ico|csv|docx?|xlsx?|zip|webmanifest)).*)",
    // Always run for API routes
    "/(api|trpc)(.*)",
  ],
};
