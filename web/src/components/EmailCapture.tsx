"use client";

import { useState } from "react";
import { Button, Input } from "./ui";

export function EmailCapture() {
  const [email, setEmail] = useState("");
  const [sent, setSent] = useState(false);

  return (
    <form
      className="flex w-full max-w-[480px] flex-col gap-3 sm:flex-row"
      onSubmit={(e) => {
        e.preventDefault();
        if (email.trim()) setSent(true);
      }}
    >
      <Input
        type="email"
        required
        placeholder="you@startup.com"
        value={email}
        onChange={(e) => setEmail(e.target.value)}
        aria-label="Work email"
      />
      <Button type="submit" className="shrink-0">
        {sent ? "You're on the list ✓" : "Get early access"}
      </Button>
    </form>
  );
}
