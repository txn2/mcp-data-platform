import type { ReactNode } from "react";
import type { ProjectSecret, ProjectSecretReason } from "@/api/portal/hooks/projects";
import { compareNames } from "@/lib/sortByName";
import { inApp } from "@/lib/inApp";

// How a project's secrets read (#3158), on its Overview and on the Secrets
// page: a name, and each reason it is there, with the application, the
// connection and the sub-project in it opening their own pages.

type Nav = (path: string) => void;

/** shortName is a secret's own name: an application's is stored as app/<application>/<name>. */
export function shortName(s: Pick<ProjectSecret, "name" | "application">): string {
  return s.application ? s.name.slice(s.name.lastIndexOf("/") + 1) : s.name;
}

export const SECRET_KIND: Record<ProjectSecret["kind"], string> = { value: "Value", totp: "TOTP" };

/** matchesSecret reports whether every word of q is in what a row shows. */
export function matchesSecret(s: ProjectSecret, q: string): boolean {
  const shown = [s.name, SECRET_KIND[s.kind], s.description ?? "", ...s.allow_connections, ...s.allow_personas, ...s.reasons.flatMap((r) => [r.text, r.project_name ?? ""])].join("\n").toLowerCase();
  return q.toLowerCase().split(/\s+/).filter(Boolean).every((w) => shown.includes(w));
}

/** byShortName orders secrets by the name shown. */
export const byShortName = (a: ProjectSecret, b: ProjectSecret) => compareNames(shortName(a), shortName(b)) || compareNames(a.name, b.name);

function Open({ to, onNavigate, children }: { to: string; onNavigate: Nav; children: ReactNode }) {
  return (
    <button
      type="button"
      className="text-left text-primary hover:underline"
      onClick={(e) => {
        e.stopPropagation();
        onNavigate(to);
      }}
    >
      {children}
    </button>
  );
}

/** SecretName is a secret's name, opening its page for a reader who may open it. */
export function SecretName({ secret, onNavigate }: { secret: ProjectSecret; onNavigate: Nav }) {
  const name = shortName(secret);
  if (!secret.path) return <span className="font-medium">{name}</span>;
  return (
    <button
      type="button"
      className="text-left font-medium hover:underline"
      onClick={(e) => {
        e.stopPropagation();
        onNavigate(inApp(secret.path));
      }}
    >
      {name}
    </button>
  );
}

/** Reason is one reason's words, what it names opening where that is a page. */
function Reason({ reason: r, onNavigate }: { reason: ProjectSecretReason; onNavigate: Nav }) {
  return (
    <>
      <Words reason={r} onNavigate={onNavigate} />
      {r.project && (
        <>
          , through{" "}
          <Open to={`/projects/${encodeURIComponent(r.project)}`} onNavigate={onNavigate}>
            {r.project_name || "a sub-project"}
          </Open>
        </>
      )}
    </>
  );
}

function Words({ reason: r, onNavigate }: { reason: ProjectSecretReason; onNavigate: Nav }) {
  // The sentence ends with the name these two open.
  const before = (name: string) => r.text.slice(0, r.text.length - name.length);
  if (r.connection && r.text.endsWith(r.connection))
    return (
      <>
        {before(r.connection)}
        <Open to="/apis" onNavigate={onNavigate}>
          {r.connection}
        </Open>
      </>
    );
  if (r.application && r.text.endsWith(r.application))
    return (
      <>
        {before(r.application)}
        <Open to={`/applications/${encodeURIComponent(r.application)}`} onNavigate={onNavigate}>
          {r.application}
        </Open>
      </>
    );
  return <>{r.text}</>;
}

/** SecretReasons is every reason a secret is there, one to a line, and how many people stored their own value of it. */
export function SecretReasons({ secret, onNavigate }: { secret: ProjectSecret; onNavigate: Nav }) {
  return (
    <div className="space-y-0.5">
      {secret.reasons.map((r) => (
        <div key={`${r.why}:${r.text}:${r.project ?? ""}`}>
          <Reason reason={r} onNavigate={onNavigate} />
        </div>
      ))}
      {!!secret.people && (
        <div className="text-muted-foreground">
          {secret.people === 1 ? "1 person has stored their own" : `${secret.people} people have stored their own`}
        </div>
      )}
      {secret.not_stored && <div className="text-destructive">Not stored</div>}
    </div>
  );
}
