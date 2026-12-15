import { Check, Circle } from "lucide-react";
import { useBranchCheck, type BranchCheck, type Site } from "@/api/portal/hooks/sites";
import { SectionCard } from "@/components/patterns/SectionCard";
import { plural } from "./releaseFormat";

/** How a step stands: done, still to do, or one that comes after. */
export type StepState = "done" | "todo" | "next";

export interface BranchStep {
  state: StepState;
  title: string;
  note: string;
}

/** carryNote is how many of the original's changes are not in the branch yet. */
function carryNote(c: BranchCheck): { done: boolean; note: string } {
  const open = c.changes.filter((x) => x.here !== "same");
  if (c.changes_total === 0) return { done: true, note: `No changes on ${c.original}` };
  if (open.length === 0) return { done: true, note: `All ${c.changes_total} the same` };
  const [first] = open;
  const only = open.length === 1 && first?.here === "changed" ? `: ${first.path}, changed in both` : "";
  return { done: false, note: `${open.length} of ${c.changes_total} not carried over${only}` };
}

/** missingNote is how many of the original's pages the branch has no page or redirect for. */
function missingNote(c: BranchCheck): { done: boolean; note: string } {
  const open = c.missing_total - c.missing_pages.filter((p) => p.left_gone).length;
  if (open <= 0) return { done: true, note: "Every page has a page or redirect" };
  return { done: false, note: `${plural(open, "page")} ${open === 1 ? "has" : "have"} no page or redirect` };
}

/** branchSteps is what an open branch goes through, from what the check knows (#3083). */
export function branchSteps(c: BranchCheck): BranchStep[] {
  const carry = carryNote(c);
  const missing = missingNote(c);
  const state = (done: boolean): StepState => (done ? "done" : "todo");
  return [
    { state: state(c.branch_release > 0), title: "This branch has a release of its own", note: c.branch_release > 0 ? `Release ${c.branch_release}` : "Publish to this branch's dev first" },
    { state: state(carry.done), title: `Carry over ${c.original}'s changes`, note: carry.note },
    { state: state(missing.done), title: "Missing pages", note: missing.note },
    { state: "next", title: `Release into ${c.original}`, note: `Lands in ${c.original}'s dev` },
    { state: "next", title: `Promote on ${c.original}`, note: "What visitors notice" },
  ];
}

const MARK: Record<StepState, string> = { done: "text-green-600 dark:text-green-400", todo: "text-amber-500", next: "text-muted-foreground" };

/** BranchSteps lists an open branch's steps, from a check already read. */
export function BranchSteps({ check }: { check: BranchCheck }) {
  return (
    <SectionCard title="Steps">
      <ol className="space-y-1" aria-label="Steps" data-testid="branch-steps">
        {branchSteps(check).map((s, i) => (
          <li key={s.title} className="flex items-start gap-2.5 py-1.5" data-state={s.state}>
            <span className={`mt-0.5 ${MARK[s.state]}`} aria-label={s.state === "done" ? "Done" : "Not done"}>
              {s.state === "done" ? <Check className="h-4 w-4" /> : <Circle className="h-4 w-4" />}
            </span>
            <div>
              <div className={`text-sm ${s.state === "next" ? "text-muted-foreground" : ""}`}>
                {i + 1}. {s.title}
              </div>
              <div className="text-xs text-muted-foreground">{s.note}</div>
            </div>
          </li>
        ))}
      </ol>
    </SectionCard>
  );
}

/** BranchStepsCard is the steps of an open branch the person manages, read on its own; nothing for any other site. */
export function BranchStepsCard({ site }: { site: Site }) {
  const open = site.branch?.status === "open" && site.permissions.manage;
  const { data } = useBranchCheck(site.name, open);
  if (!open || !data) return null;
  return <BranchSteps check={data} />;
}
