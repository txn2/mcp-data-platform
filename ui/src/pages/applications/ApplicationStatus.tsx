import type { ApplicationSummary } from "@/api/portal/hooks/applications";
import { Badge } from "@/components/ui/badge";

// How an application stands in the list (#2950), from the counts of what its
// status reports.

type Note = { text: string; variant: "danger" | "warning" };

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/** Each thing an application needs someone for, the worst first. */
export function statusNotes(a: ApplicationSummary): Note[] {
  const c = a.counts;
  if (!c) return [];
  const out: Note[] = [];
  if (c.problems > 0) out.push({ text: plural(c.problems, "problem", "problems"), variant: "danger" });
  if (c.blocking > 0) out.push({ text: plural(c.blocking, "stops a release", "stop a release"), variant: "danger" });
  if (c.unreleased > 0) out.push({ text: plural(c.unreleased, "unreleased part", "unreleased parts"), variant: "warning" });
  for (const m of c.migrations.filter((x) => x.pending > 0)) {
    out.push({ text: `${plural(m.pending, "migration", "migrations")} pending${m.environment ? ` in ${m.environment}` : ""}`, variant: "warning" });
  }
  return out;
}

/** Whether an application's status could not be read. */
function unknown(a: ApplicationSummary): boolean {
  return a.counts?.known === false;
}

/** Whether someone should look at an application: something to do, or a status that could not be read. */
export function needsAttention(a: ApplicationSummary): boolean {
  return unknown(a) || statusNotes(a).length > 0;
}

/** ApplicationStatus is an application's status as badges. */
export function ApplicationStatus({ application: a }: { application: ApplicationSummary }) {
  const notes = statusNotes(a);
  if (!a.counts) return null;
  if (notes.length === 0 && !unknown(a)) return <span className="text-sm text-muted-foreground">Nothing to do</span>;
  return (
    <span className="flex flex-wrap items-center gap-1.5">
      {notes.map((n) => (
        <Badge key={n.text} variant={n.variant}>
          {n.text}
        </Badge>
      ))}
      {unknown(a) && (
        <>
          <Badge variant="muted">Status unknown</Badge>
          <span className="text-xs text-muted-foreground">It could not be read in time.</span>
        </>
      )}
    </span>
  );
}
