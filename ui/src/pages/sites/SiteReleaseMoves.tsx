import type { Site, SiteDeployment, SiteReleaseDetail } from "@/api/portal/hooks/sites";
import { SectionCard } from "@/components/patterns/SectionCard";
import { day, when } from "./siteFormat";

/** Whose decision moved an environment an agent asked to move (#2643). */
const DECIDED: Record<string, string> = {
  elicitation: "accepted by the person when their agent asked",
  approval: "approved by a person in Approvals",
  environment_setting: "with no person asked, as the environment allows",
};

/** One line of where a release has served: what happened, and who and when. */
export interface MoveLine {
  what: string;
  meta: string;
  /** False for a move that took the release out, and for an environment not serving it. */
  current: boolean;
}

/** What each kind of move that serves a release says, given the environment and the move. */
const SERVED: Record<string, (env: string, d: SiteDeployment) => string> = {
  publish: (env) => `Published to ${env}`,
  promote: (env) => `Promoted to ${env}`,
  rollback: (env) => `${env} rolled back to it`,
  application: (env) => `Released to ${env} for an application`,
  offline: (env) => `${env} taken offline`,
  online: (env) => `${env} back online`,
  redirect: (env) => `${env} redirected`,
  rename: (env, d) => (d.detail ? `${d.detail} renamed to ${env}` : `${env} renamed`),
};

/** moveWhat is what one move did to release n, in the words the page uses. */
function moveWhat(d: SiteDeployment, n: number): string {
  const env = d.environment;
  if (d.to_release !== n) return `Replaced in ${env} by release ${d.to_release}`;
  return SERVED[d.action]?.(env, d) ?? `${d.action} in ${env}`;
}

/**
 * moveLines is every move naming release n, oldest first, then where each of
 * the site's environments stands now (#2895). Moves come newest first.
 */
export function moveLines(release: Pick<SiteReleaseDetail, "number" | "deployments" | "pruned" | "pruned_at">, owner?: Pick<Site, "environments">): MoveLine[] {
  const n = release.number;
  const out: MoveLine[] = [...release.deployments].reverse().map((d) => {
    const decided = d.decided_by ? DECIDED[d.decided_by] : "";
    return {
      what: moveWhat(d, n),
      meta: [when(d.created_at), d.actor, decided].filter(Boolean).join(" · "),
      current: d.to_release === n,
    };
  });
  if (release.pruned) {
    out.push({ what: "Removed by the daily cleanup", meta: release.pruned_at ? day(release.pruned_at) : "", current: false });
    return out;
  }
  for (const e of owner?.environments ?? []) {
    if (e.release === n) out.push({ what: `Serving in ${e.name} now`, meta: "", current: true });
    else out.push({ what: `Not in ${e.name}`, meta: e.release > 0 ? `${e.name} serves release ${e.release}` : `${e.name} has no release`, current: false });
  }
  return out;
}

// ReleaseMoves is where a release has served: every move that put it into an
// environment or took it out, with who and when, and then where each
// environment stands now (#2895).
export function ReleaseMoves({ release, owner }: { release: SiteReleaseDetail; owner?: Site }) {
  const lines = moveLines(release, owner);
  return (
    <SectionCard title="Where it has served">
      {lines.length === 0 ? (
        <p className="text-sm text-muted-foreground">No environment has served this release.</p>
      ) : (
        <ol className="space-y-3" data-testid="release-moves">
          {lines.map((l, i) => (
            <li key={`${i}-${l.what}`} className="grid grid-cols-[0.875rem_minmax(0,1fr)] gap-3">
              <span className={`mt-1.5 h-2.5 w-2.5 rounded-full bg-primary ${l.current ? "" : "opacity-40"}`} aria-hidden />
              <div className="flex flex-col gap-0.5">
                <span className="text-sm">{l.what}</span>
                {l.meta && <span className="break-words text-xs text-muted-foreground">{l.meta}</span>}
              </div>
            </li>
          ))}
        </ol>
      )}
    </SectionCard>
  );
}
