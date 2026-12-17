import { RefreshCw } from "lucide-react";
import type { Certificate, CertificateCheck } from "@/api/portal/hooks/sites";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { formatSince } from "@/components/inbox/waitingText";

// CertificateCell is the certificate a domain serves (#3114), as the platform
// last read it: its state, issuer and expiry, what went wrong, the addresses
// the name resolves to beside the platform's own, and when it was checked.
// Check again is offered where onCheck is given.

type Variant = "success" | "warning" | "danger" | "muted" | "info";

const expiry = new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric", year: "numeric" });

function badgeOf(c: Certificate | undefined, checking: boolean): { label: string; variant: Variant } {
  if (checking) return { label: "Checking…", variant: "info" };
  if (!c) return { label: "Waiting for the first check", variant: "muted" };
  switch (c.state) {
    case "issued":
      return { label: "Issued", variant: "success" };
    case "expiring":
      return { label: expiresIn(c.days_left ?? 0), variant: "warning" };
    case "expired":
      return { label: "Expired", variant: "danger" };
    case "not_served":
      return { label: "Not yet served", variant: "muted" };
    default:
      return { label: "Not checked", variant: "danger" };
  }
}

export function expiresIn(days: number): string {
  if (days <= 0) return "Expires today";
  return days === 1 ? "Expires in 1 day" : `Expires in ${days} days`;
}

function issuedLine(c: Certificate): string {
  const parts: string[] = [];
  if (c.issuer) parts.push(c.issuer);
  const d = c.not_after ? new Date(c.not_after) : null;
  if (d && !Number.isNaN(d.getTime())) parts.push(`${c.state === "expired" ? "expired" : "expires"} ${expiry.format(d)}`);
  return parts.join(" · ");
}

// problem is the one sentence that says what is wrong, if anything.
function problem(c: Certificate): string {
  if (c.state === "private") {
    const where = c.addresses.length > 0 ? `Resolves to a private address (${c.addresses.join(", ")}).` : "Resolves to a private address, or is an internal name.";
    return `${where} The platform does not connect to private, loopback or link-local addresses.`;
  }
  return c.last_error ?? "";
}

function addressesLine(c: Certificate): string {
  if (!c.expected?.length || c.addresses.length === 0) return "";
  return `Resolves to ${c.addresses.join(", ")}; the platform serves from ${c.expected.join(", ")}.`;
}

function checkedLine(c: Certificate): string {
  const since = formatSince(c.checked_at);
  if (!since) return "";
  // "Just now" and "Yesterday" read in the middle of a sentence; a weekday or a date keeps its capital.
  return `checked ${/^(Just|Yesterday)/.test(since) ? since.charAt(0).toLowerCase() + since.slice(1) : since}`;
}

const clock = new Intl.DateTimeFormat("en-US", { hour: "numeric", minute: "2-digit" });

/** heldNote says when the next check runs, for a Check again within a minute of the last. */
export function heldNote(answer: CertificateCheck): string {
  const at = answer.next_check_at ? new Date(answer.next_check_at) : null;
  const next = at && !Number.isNaN(at.getTime()) ? ` Check again after ${clock.format(at)}.` : "";
  return `Checked less than a minute ago.${next}`;
}

const MUTED = "text-muted-foreground";
const RED = "text-red-700 dark:text-red-300";
const AMBER = "text-amber-700 dark:text-amber-300";

// linesOf is what the cell says under its badge, each with its colour.
function linesOf(c: Certificate | undefined, checking: boolean): { text: string; tone: string }[] {
  if (!c) return [];
  const bad = c.state === "private" || c.state === "expired";
  return [
    { text: issuedLine(c), tone: MUTED },
    { text: problem(c), tone: `break-words ${bad ? RED : AMBER}` },
    { text: addressesLine(c), tone: `break-words ${MUTED}` },
    { text: checking ? "" : checkedLine(c), tone: MUTED },
  ];
}

export function CertificateCell({
  certificate,
  checking = false,
  onCheck,
  held,
  error,
}: {
  certificate?: Certificate;
  checking?: boolean;
  onCheck?: () => void;
  held?: string;
  error?: string;
}) {
  const badge = badgeOf(certificate, checking);
  const lines = [...linesOf(certificate, checking), { text: held ?? "", tone: MUTED }, { text: error ?? "", tone: RED }].filter((l) => l.text);
  return (
    <div className="flex flex-col gap-1" data-testid="certificate-cell">
      <div>
        <Badge variant={badge.variant}>{badge.label}</Badge>
      </div>
      {lines.map((l) => (
        <div key={l.text} className={`text-xs ${l.tone}`}>
          {l.text}
        </div>
      ))}
      {onCheck && (
        <div>
          <Button size="sm" variant="outline" onClick={onCheck} disabled={checking}>
            <RefreshCw className="h-3.5 w-3.5" aria-hidden />
            {checking ? "Checking…" : "Check again"}
          </Button>
        </div>
      )}
    </div>
  );
}
