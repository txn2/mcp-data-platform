import type { ReactNode } from "react";
import { CircleCheck, CircleX, Clock, Info, TriangleAlert } from "lucide-react";

import { cn } from "@/lib/utils";

const TONES = {
  ok: { icon: CircleCheck, line: "border-l-primary", sign: "text-ok" },
  info: { icon: Info, line: "border-l-primary", sign: "text-muted-foreground" },
  wait: { icon: Clock, line: "border-l-warn", sign: "text-warn" },
  warn: { icon: TriangleAlert, line: "border-l-warn", sign: "text-warn" },
  bad: { icon: CircleX, line: "border-l-destructive", sign: "text-destructive" },
};

/** The answer a part of the page starts with, and what to do about it. */
export function StateCard({ tone, title, children, actions }: { tone: keyof typeof TONES; title: string; children?: ReactNode; actions?: ReactNode }) {
  const { icon: Icon, line, sign } = TONES[tone];
  return (
    <section aria-label={title} data-state={tone} className={cn("flex min-w-0 flex-wrap items-center gap-3 rounded-lg border border-l-3 bg-card px-3.5 py-3", line)}>
      <div className="min-w-0 flex-1 basis-80">
        <h2 className="flex items-start gap-2 text-base font-semibold">
          <Icon aria-hidden className={cn("mt-0.5 size-4.5 shrink-0", sign)} />
          <span className="min-w-0 wrap-anywhere">{title}</span>
        </h2>
        <div className="mt-1 wrap-anywhere text-muted-foreground">{children}</div>
      </div>
      {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
    </section>
  );
}
