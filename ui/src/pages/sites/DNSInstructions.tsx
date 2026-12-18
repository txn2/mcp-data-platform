import { useEffect, useState } from "react";
import { Check, Copy } from "lucide-react";
import type { DNSGuide } from "@/api/portal/hooks/siteDomainTypes";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { useAuthStore } from "@/stores/auth";

const SETTINGS_PATH = `${(import.meta.env.BASE_URL || "/").replace(/\/$/, "")}/admin/settings/sites`;

/** How long Copy prompt reads "Copied". */
export const COPIED_MS = 2000;

// The shape of a hostname the platform fills instructions for: labels of
// letters, digits and hyphens, at least two of them. The server decides; this
// only says early that what is typed is not one yet.
const HOSTNAME = /^(?=.{1,253}$)([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/i;

/** hostnameProblem is the inline error for what is typed into Add domain's Domain field, "" when there is none. */
export function hostnameProblem(typed: string): string {
  const host = typed.trim().replace(/\.$/, "");
  if (!host || HOSTNAME.test(host)) return "";
  return "Enter a full hostname, such as shop.example.com.";
}

/** isHostname says whether the instructions can be filled in for what is typed. */
export function isHostname(typed: string): boolean {
  const host = typed.trim();
  return !!host && !hostnameProblem(host);
}

// DNSInstructions is which DNS record a domain needs, as the deployment's
// administrator wrote it (#3045): on a site's Domains tab, Admin > Domains,
// both Add domain dialogs and a domain's row until its certificate is issued.
// The server fills it in for the domain (#3136) and sends it only to someone
// who manages the site or an administrator; with a prompt, Copy prompt copies
// it for the person's DNS provider's assistant. With none saved it shows
// nothing, or, where emptyNote is set, a link to the setting for an administrator.
export function DNSInstructions({ text, guide, emptyNote, compact }: { text?: string; guide?: DNSGuide; emptyNote?: boolean; compact?: boolean }) {
  const isAdmin = useAuthStore((s) => s.user?.is_admin ?? false);
  const shown = guide?.dns_instructions ?? text;
  if (shown) return <Instructions text={shown} prompt={guide?.dns_prompt} compact={!!compact} />;
  if (!emptyNote || !isAdmin) return null;
  return (
    <p className="text-sm text-muted-foreground">
      No DNS instructions are saved, so people adding a domain are not told which record to create.{" "}
      <a href={SETTINGS_PATH} className="text-primary underline underline-offset-2">
        Add DNS instructions
      </a>
      .
    </p>
  );
}

function Instructions({ text, prompt, compact }: { text: string; prompt?: string; compact: boolean }) {
  return (
    <section aria-label="DNS instructions" className={`rounded-lg border border-blue-500/30 bg-blue-500/5 ${compact ? "px-3 py-2" : "px-4 py-3"}`}>
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-medium">DNS instructions</h3>
        {prompt && <CopyPrompt prompt={prompt} />}
      </div>
      <div className="break-words">
        <MarkdownRenderer content={text} bare />
      </div>
      {prompt && !compact && <p className="mt-2 text-xs text-muted-foreground">For your DNS provider's assistant: it asks for exactly these changes.</p>}
    </section>
  );
}

// CopyPrompt copies the prompt for a DNS provider's assistant, and says so for two seconds.
function CopyPrompt({ prompt }: { prompt: string }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = setTimeout(() => setCopied(false), COPIED_MS);
    return () => clearTimeout(t);
  }, [copied]);
  const copy = () => {
    void navigator.clipboard?.writeText(prompt).then(() => setCopied(true));
  };
  return (
    <Button size="sm" variant="outline" onClick={copy} title="For your DNS provider's assistant: it asks for exactly these changes.">
      {copied ? <Check className="h-3.5 w-3.5" aria-hidden /> : <Copy className="h-3.5 w-3.5" aria-hidden />}
      {copied ? "Copied" : "Copy prompt"}
    </Button>
  );
}

// RowDNS is the DNS instructions filled in for a domain whose certificate is
// not issued yet (#3136), folded under its certificate on its row.
export function RowDNS({ guide }: { guide?: DNSGuide }) {
  if (!guide?.dns_instructions) return null;
  return (
    <details className="mt-1 text-xs" data-testid="row-dns">
      <summary className="cursor-pointer text-primary">DNS instructions</summary>
      <div className="mt-1">
        <DNSInstructions guide={guide} compact />
      </div>
    </details>
  );
}
