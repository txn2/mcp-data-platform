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

const THINGS = { query: "", dataset: "The dataset is added", definition: "The definition is added" };

function added({ rows = 0, added: found, replaces, name }: RuleTrial, d: RuleDraft): Head {
  const query = d.adds === "query";
  return {
    tone: "ok",
    title: query ? (rows ? `${plural(rows, "row")} added` : "An empty list is added") : THINGS[d.adds],
    lines: [
      query && !rows ? "The query found nothing for these values." : "",
      rows >= MOST_ROWS ? "That is the most that can be added. The query may find more." : "",
      rows >= MANY_ROWS ? `All of it goes to the assistant with every answer, about ${sayCount(JSON.stringify(found).length)} characters. Use LIMIT, or add up in the query.` : "",
      replaces ? `It replaces “${name}”, which the answer has already. Use another name to keep both.` : "",
    ],
  };
}

const MISSING = 5;

/** What the rule does with the sample, in words. */
export function headOf(t: RuleTrial, d: RuleDraft): Head {
  if (!t.applies) {
    const lacks = (t.missing ?? []).map((m) => `“${m.replace(/^\$\.(response\.)?/, "")}”`);
    const more = lacks.length - MISSING;
    return { tone: "wait", title: "The rule does not apply", lines: [`The sample answer has no field ${lacks.slice(0, MISSING).join(" and ")}${more > 0 ? ` and ${more} more` : ""}. The assistant gets the answer unchanged.`] };
  }
  if (t.error || !t.has_added) return { tone: "bad", title: "Nothing was added", lines: [t.error ?? "", "The assistant gets the answer unchanged, with a warning that names this rule."] };
  return added(t, d);
}

const saySent = (v: unknown) => (v === "" ? "empty" : `${String(v).slice(0, 100)}, ${typeof v === "number" ? "a number" : "a text"}`);

export function RuleResult({ trial, d, stale, children }: { trial?: RuleTrial; d: RuleDraft; stale: boolean; children?: ReactNode }) {
  if (!trial) return <SectionCard title="What the assistant gets">{children ?? <p className="text-muted-foreground">Press “Test” to see what the rule adds to the sample answer. The test runs the query. It does not save the rule.</p>}</SectionCard>;
  const { tone, title, lines } = headOf(trial, d);
  const values = Object.entries(trial.values ?? {});
  return (
    <SectionCard title="What the assistant gets">
      <div className="grid gap-3">
        {stale && <Note>Something was changed since this test. Test it again.</Note>}
        <div className="grid gap-1"><h3 className="font-semibold"><Status tone={tone} word={title} /></h3>{lines.filter(Boolean).map((line) => <p key={line} className="wrap-anywhere">{line}</p>)}</div>
        {values.length > 0 && <section aria-label="Values in the query"><h3 className="font-semibold">Values in the query</h3><ul>{values.map(([name, v]) => <li key={name} className="wrap-anywhere"><code className="font-mono text-code">:{name}</code> is {saySent(v)}</li>)}</ul></section>}
        {trial.has_added && <><JsonBlock title="Added" value={{ [trial.name ?? d.as]: trial.added }} /><JsonBlock title="The whole answer" value={trial.response} /></>}
      </div>
    </SectionCard>
  );
}
