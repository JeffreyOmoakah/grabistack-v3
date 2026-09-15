import type { Metadata } from "next";
import localFont from "next/font/local";
import { ApiAuthLayer } from "@/components/auth";
import "./globals.css";

const labil = localFont({
  src: [
    {
      path: "../fonts/LabilGrotesk.woff2",
      weight: "100 900",
      style: "normal",
    },
  ],
  variable: "--font-labil",
  display: "swap",
  fallback: [
    "ui-sans-serif",
    "system-ui",
    "-apple-system",
    "Segoe UI",
    "Roboto",
    "sans-serif",
  ],
});

export const metadata: Metadata = {
  title: {
    default: "Grabistack — The Reddit Demand Engine for Your SaaS Idea",
    template: "%s — Grabistack",
  },
  description:
    "Give us your SaaS idea. We show you what real people on Reddit are saying about the problem — raw evidence, not manufactured scores.",
};

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="en" className={labil.variable}>
      <body>
        <ApiAuthLayer>{children}</ApiAuthLayer>
      </body>
    </html>
  );
}
