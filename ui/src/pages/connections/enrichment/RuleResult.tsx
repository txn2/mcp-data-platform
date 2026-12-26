import type { ReactNode } from "react";

import type { RuleTrial } from "@/api/admin/hooks/enrichmentRules";
import { SectionCard } from "@/components/patterns/SectionCard";
import { JsonBlock } from "@/components/ui/json";
import { Note } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import type { Tone } from "@/lib/status";
import { plural, sayCount } from "@/lib/values";
import type { RuleDraft } from "./draft";

const MOST_ROWS = 1000;
const MANY_ROWS = 100;

interface Head { tone: Tone; title: string; lines: string[] }

const THINGS = { query: "", dataset: "Dataset added", definition: "Definition added" };

function added({ rows = 0, added: found, replaces, name }: RuleTrial, d: RuleDraft): Head {
  const query = d.adds === "query";
  return {
    tone: "ok",
    title: query ? (rows ? `${plural(rows, "row")} added` : "Empty list added") : THINGS[d.adds],
    lines: [
      query && !rows ? "The query returned no rows for these values." : "",
      rows >= MOST_ROWS ? "This is the maximum number of rows. The query may return more." : "",
      rows >= MANY_ROWS ? `All rows are sent to the assistant with every response, about ${sayCount(JSON.stringify(found).length)} characters. Use LIMIT or aggregate the data in the query.` : "",
      replaces ? `This replaces the field “${name}” of the response. Use another name to keep both.` : "",
    ],
  };
}

const MISSING = 5;

/** What the rule does with the sample, in words. */
export function headOf(t: RuleTrial, d: RuleDraft): Head {
  if (!t.applies) {
    const lacks = (t.missing ?? []).map((m) => `“${m.replace(/^\$\.(response\.)?/, "")}”`);
    const more = lacks.length - MISSING;
    return { tone: "wait", title: "The rule does not apply", lines: [`The sample response has no field ${lacks.slice(0, MISSING).join(" and ")}${more > 0 ? ` and ${more} more` : ""}. The assistant receives the original response.`] };
  }
  if (t.error || !t.has_added) return { tone: "bad", title: "No data was added", lines: [t.error ?? "", "The assistant receives the original response with a warning that names this rule."] };
  return added(t, d);
}

const saySent = (v: unknown) => (v === "" ? "empty" : `${String(v).slice(0, 100)}, ${typeof v === "number" ? "number" : "text"}`);

export function RuleResult({ trial, d, stale, children }: { trial?: RuleTrial; d: RuleDraft; stale: boolean; children?: ReactNode }) {
  if (!trial) return <SectionCard title="Response to the assistant">{children ?? <p className="text-muted-foreground">Select “Test” to preview the rule with the sample response. The test runs the query but does not save the rule.</p>}</SectionCard>;
  const { tone, title, lines } = headOf(trial, d);
  const values = Object.entries(trial.values ?? {});
  return (
    <SectionCard title="Response to the assistant">
      <div className="grid gap-3">
        {stale && <Note>The rule was changed after this test. Run the test again.</Note>}
        <div className="grid gap-1"><h3 className="font-semibold"><Status tone={tone} word={title} /></h3>{lines.filter(Boolean).map((line) => <p key={line} className="wrap-anywhere">{line}</p>)}</div>
        {values.length > 0 && <section aria-label="Query values"><h3 className="font-semibold">Query values</h3><ul>{values.map(([name, v]) => <li key={name} className="wrap-anywhere"><code className="font-mono text-code">:{name}</code> is {saySent(v)}</li>)}</ul></section>}
        {trial.has_added && <><JsonBlock title="Added" value={{ [trial.name ?? d.as]: trial.added }} /><JsonBlock title="Full response" value={trial.response} /></>}
      </div>
    </SectionCard>
  );
}
