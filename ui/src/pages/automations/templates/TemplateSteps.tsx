import type { Template } from "@/api/automations/templates";
import { DocumentCard } from "@/components/ui/document-parts";
import { Note } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";
import { DOES, doesOf, wordsOf } from "../flow/stepWords";
import { stepsIn, treeOf } from "../flow/tree";
import { Few } from "../parts/Few";
import { quoted } from "../words";

// What a template does, and what of that is outside of its vendor's system.

const MOST_STEPS = 12;
const NAMED = 3;
const NAME_MAX = 60;

const systemsOf = ({ systems = [] }: Template, only: (s: Template["systems"][number]) => boolean) => systems.filter(only).map((s) => s.name);
function listNames(names: string[]): string {
  const shown = names.slice(0, NAMED).map((n) => quoted(n, NAME_MAX));
  const last = names.length > NAMED ? `${sayCount(names.length - NAMED)} more` : shown.length > 1 ? shown.pop() : undefined;
  return `${shown.join(", ")}${last ? ` and ${last}` : ""}`;
}

/** "2 steps work outside Stripe, with “warehouse”". */
export function sayOutside(t: Template): string {
  const n = t.outside?.length ?? 0;
  if (n === 0) return "";
  const with_ = systemsOf(t, () => true);
  return `${plural(n, "step works", "steps work")} outside ${t.vendor}${with_.length ? `, with ${listNames(with_)}` : ""}.`;
}

function Around({ template: t }: { template: Template }) {
  const outside = sayOutside(t);
  const cannot = systemsOf(t, (s) => Boolean(s.cannot_use));
  return (
    <>
      {outside ? <Note tone="warn" title={outside}>Check that this data may go there.</Note> : <p>No step works outside {t.vendor}.</p>}
      {cannot.length > 0 && <Note tone="warn" title={`You cannot use ${listNames(cannot)}.`}>Your copy would stop there. Change that step in your copy, or ask an administrator for access.</Note>}
    </>
  );
}

export function TemplateSteps({ template: t }: { template: Template }) {
  const { flow, step_names: names, outside = [], vendor } = t;
  if (!flow?.ok) return <DocumentCard title="What it does"><p><b>The steps could not be read from the code.</b> Read the code before you use this template.</p></DocumentCard>;
  const placed = stepsIn(treeOf(flow)).flatMap((x) => [x.step, ...x.also]);
  const steps = (placed.length ? placed : flow.nodes).filter((s) => s.role !== "input");
  if (steps.length === 0) return <DocumentCard title="What it does"><p>It works with no other system.</p></DocumentCard>;
  return (
    <DocumentCard title="What it does">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <Around template={t} />
        <Few items={steps} most={MOST_STEPS}>
          {(shown) => (
            <ol>
              {shown.map((step, i) => {
                const { name, on } = wordsOf(step, names);
                const { icon: Icon, text } = DOES[doesOf(step)];
                return (
                  <li key={step.id} className="flex items-start gap-3 border-t py-2.5 first:border-t-0">
                    <span className="min-w-5 text-muted-foreground tabular-nums">{sayCount(i + 1)}</span>
                    <Icon aria-hidden className={cn("mt-0.5 size-4 shrink-0", text)} />
                    <span className="grid min-w-0 flex-1 gap-0.5">
                      <span className="flex flex-wrap items-center gap-x-2 gap-y-1"><b className="font-semibold wrap-anywhere">{name}</b>{outside.includes(step.id) && <span className="rounded-sm border bg-warn-surface px-1.5 text-xs">Outside {vendor}</span>}</span>
                      {on && <span className="text-xs text-muted-foreground wrap-anywhere">{on}</span>}
                    </span>
                  </li>
                );
              })}
            </ol>
          )}
        </Few>
      </div>
    </DocumentCard>
  );
}
