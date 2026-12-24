import { StatusMark } from "@/components/ui/status";
import type { Tone } from "@/lib/status";

const TONES: Record<"success" | "error" | "warning" | "neutral", Tone> = { success: "ok", error: "bad", warning: "warn", neutral: "off" };

/** A status whose word the caller has already chosen. */
export function StatusBadge({ variant, children }: { variant: keyof typeof TONES; children: React.ReactNode }) {
  return (
    <span className="inline-flex min-w-0 items-baseline gap-1.75">
      <StatusMark tone={TONES[variant]} />
      <span className="min-w-0 wrap-anywhere">{children}</span>
    </span>
  );
}
