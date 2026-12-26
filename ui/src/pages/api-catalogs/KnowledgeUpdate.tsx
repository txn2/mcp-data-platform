import { useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";

import type { KnowledgeChange, KnowledgeChangeItem, KnowledgeReport } from "@/api/admin/hooks/apiKnowledge";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { CompareText } from "@/components/ui/compare";
import { TextBox } from "@/components/ui/document-parts";
import { Status } from "@/components/ui/status";
import type { Tone } from "@/lib/status";
import { plural, sayWhen } from "@/lib/values";
import { Few } from "@/pages/connections/parts";

// One update of a vendor's pages and automations: what it changes, item by
// item (#3459).

const ORDER = ["removed", "changed", "added"] as const;
const WORDS = { removed: "Removed", changed: "Last changed", added: "New" } as const;

/** "1 page and 2 automations changed, 3 pages new" */
export function sayUpdate({ pages, automations, first }: KnowledgeReport): string {
  const parts = ORDER.map((change) => {
    const p = pages.filter((x) => x.change === change).length;
    const a = automations.filter((x) => x.change === change).length;
    const what = [p && plural(p, "page"), a && plural(a, "automation")].filter(Boolean).join(" and ");
    return what && (first ? what : `${what} ${change === "added" ? "new" : change}`);
  });
  return parts.filter(Boolean).join(", ") || "No changes";
}

const nameOf = (item: KnowledgeChangeItem) => item.title || item.name;

function whatItIs({ kind, change, version, from }: KnowledgeChangeItem): string {
  if (!kind) return "Page";
  if (kind === "template") return "Template";
  if (!version) return "Library";
  return change === "changed" && from ? `Library, version ${version} instead of ${from}` : `Library, version ${version}`;
}

function Text({ item }: { item: KnowledgeChangeItem }) {
  if (item.before && item.after) return <CompareText label={`Changes in ${nameOf(item)}`} before={item.before.trim()} after={item.after.trim()} />;
  return <TextBox label={`Content of ${nameOf(item)}`}>{(item.after || item.before || "").trim()}</TextBox>;
}

function Item({ item }: { item: KnowledgeChangeItem }) {
  const [open, setOpen] = useState(false);
  const readable = Boolean(item.before || item.after);
  const show = item.change === "changed" ? "View changes" : "View content";
  return (
    <li className="border-b py-1.5 last:border-b-0">
      <div className="flex flex-wrap items-start gap-x-3">
        <span className="min-w-0 flex-1 basis-40"><b className="wrap-anywhere">{nameOf(item)}</b><span className="block text-muted-foreground">{whatItIs(item)}</span></span>
        <span>{WORDS[item.change]}</span>
        {readable && <Button type="button" variant="link" className="px-1 max-md:min-w-11" aria-expanded={open} title={`${show}: ${nameOf(item)}`} onClick={() => setOpen(!open)}>{open ? "Hide" : show}</Button>}
      </div>
      {open && <div className="grid gap-1.5 py-2"><Text item={item} /></div>}
    </li>
  );
}

const FEW = 8;

/** Every page and automation that is different, and what was left out and why. */
export function UpdateItems({ report }: { report: KnowledgeReport }) {
  const items = [...report.pages, ...report.automations].sort((a, b) => ORDER.indexOf(a.change) - ORDER.indexOf(b.change));
  const out = [...report.held, ...report.skipped];
  return (
    <div className="grid gap-3">
      <Few items={items} few={FEW} label="Changes in this update" idOf={(i) => `${i.kind ?? "page"}/${i.name}`}>{(i) => <Item item={i} />}</Few>
      {out.length > 0 && (
        <section aria-label="Skipped">
          <h3 className="font-semibold">Skipped</h3>
          <Few items={out} few={FEW} idOf={(f) => `${f.kind}/${f.name}`}>{(f) => <li className="border-b py-1.5 last:border-b-0"><b className="wrap-anywhere">{f.name}</b><span className="block text-muted-foreground wrap-anywhere">{f.reason}</span></li>}</Few>
        </section>
      )}
    </div>
  );
}

const CAME_TO: Record<KnowledgeChange["status"], { word: string; tone: Tone }> = {
  applied: { word: "Applied", tone: "ok" },
  discarded: { word: "Dismissed", tone: "off" },
  pending: { word: "Waiting for review", tone: "warn" },
};

function useWho({ status, decided_by, created_by }: KnowledgeChange): string {
  const applied = status === "applied";
  const person = decided_by || (applied ? created_by : "");
  const by = useName(person || undefined) ?? person;
  return by ? `, by ${by}` : applied ? ", automatically" : "";
}

export function EarlierUpdate({ update }: { update: KnowledgeChange }) {
  const [open, setOpen] = useState(false);
  const who = useWho(update);
  const { word, tone } = CAME_TO[update.status];
  const Sign = open ? ChevronDown : ChevronRight;
  return (
    <li className="border-b py-1 last:border-b-0">
      <Button type="button" variant="ghost" wrap aria-expanded={open} className="h-auto w-full justify-start gap-2 px-1 py-1.5 text-left font-normal" onClick={() => setOpen(!open)}>
        <Sign aria-hidden className="size-4 shrink-0 self-start" />
        <span className="min-w-0 flex-1 wrap-anywhere">
          {update.report.first && "First version: "}{sayUpdate(update.report)}
          <span className="block text-muted-foreground">{sayWhen(new Date(update.decided_at ?? update.created_at))}{who}</span>
        </span>
        <Status word={word} tone={tone} className="shrink-0" />
      </Button>
      {open && <div className="py-2 pl-7"><UpdateItems report={update.report} /></div>}
    </li>
  );
}
