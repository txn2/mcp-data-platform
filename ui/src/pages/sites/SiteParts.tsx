import { Building2, ExternalLink, Globe, Lock, User, Users } from "lucide-react";
import { answersAnyone, type SiteEnvironment, type SiteGrant } from "@/api/portal/hooks/sites";
import { ExternalBadge } from "@/components/ExternalBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";

// The small pieces the site pages share (#2604): an environment's access badge,
// an address link, a refusal, and the chips naming who an environment is
// shared with.

/** AddressAccess says whether one address answers anyone or asks for a sign-in (#2619). */
export function AddressAccess({ isPublic }: { isPublic: boolean }) {
  return isPublic ? (
    <Badge variant="info">
      <Globe aria-hidden />
      Public
    </Badge>
  ) : (
    <Badge variant="muted">
      <Lock aria-hidden />
      Private
    </Badge>
  );
}

/** AccessBadge is an environment's: Public domain when one of its domains answers anyone, else Private. */
export function AccessBadge({ env }: { env: Pick<SiteEnvironment, "public_domains"> }) {
  return answersAnyone(env) ? (
    <Badge variant="info">
      <Globe aria-hidden />
      Public domain
    </Badge>
  ) : (
    <Badge variant="muted">
      <Lock aria-hidden />
      Private
    </Badge>
  );
}

/** An address that opens in a new tab; muted for one listed after the address people use. */
export function AddressLink({ href, text, muted = false }: { href: string; text: string; muted?: boolean }) {
  return (
    <a
      className={`inline-flex min-w-0 items-center gap-1 break-all font-mono text-sm hover:underline ${muted ? "text-muted-foreground" : "text-primary"}`}
      href={href}
      target="_blank"
      rel="noreferrer"
      title="Open in a new tab"
    >
      {text}
      <ExternalLink className="h-3 w-3 shrink-0" aria-hidden />
    </a>
  );
}

export function Failure({ text, testId }: { text: string | null; testId?: string }) {
  if (!text) return null;
  return (
    <Alert variant="destructive" data-testid={testId}>
      <AlertDescription>{text}</AlertDescription>
    </Alert>
  );
}

/** The everyone-internal entry an environment's chips and the Access table show. */
export const EVERYONE_INTERNAL = "Everyone internal";

/** Who a grant names, for a chip or a table row. */
export function grantName(g: SiteGrant): string {
  return g.persona || g.email;
}

/** Whether a view grant opens env: a grant naming no environments opens every private one. */
export function grantOpens(g: SiteGrant, env: string): boolean {
  return g.level === "view" && (g.environments.length === 0 || g.environments.includes(env));
}

export function ShareChip({ label, kind, external }: { label: string; kind: "person" | "persona" | "internal"; external?: boolean }) {
  const Icon = kind === "persona" ? Users : kind === "internal" ? Building2 : User;
  return (
    <span className="inline-flex max-w-full items-center gap-1.5 rounded-full border bg-card px-2.5 py-0.5 text-xs">
      <Icon className="h-3 w-3 shrink-0" aria-hidden />
      <span className="break-all">{label}</span>
      {external && <ExternalBadge />}
    </span>
  );
}

/**
 * ApplicationLink opens an application's page in the portal (#2735): an
 * address a reader can open in a new tab, and an in-app move on a plain click.
 */
export function ApplicationLink({ name, onNavigate }: { name: string; onNavigate: (path: string) => void }) {
  return <PortalLink path={`/applications/${encodeURIComponent(name)}`} text={name} onNavigate={onNavigate} />;
}

/** SiteLink opens a site's page in the portal, as a branch names its original (#2893). */
export function SiteLink({ name, onNavigate }: { name: string; onNavigate: (path: string) => void }) {
  return <PortalLink path={`/sites/${encodeURIComponent(name)}`} text={name} onNavigate={onNavigate} />;
}

/** PortalLink is an address of the portal, moved to in place on a plain click. */
export function PortalLink({ path, text, onNavigate }: { path: string; text: string; onNavigate: (path: string) => void }) {
  return (
    <a
      href={`/portal${path}`}
      className="break-words text-primary hover:underline"
      onClick={(e) => {
        if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
        e.preventDefault();
        onNavigate(path);
      }}
    >
      {text}
    </a>
  );
}
