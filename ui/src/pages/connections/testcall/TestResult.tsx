import { useState, type ReactNode } from "react";
import { Copy } from "lucide-react";

import type { ConnectionHandler, NotApplying, TestCall, TestOutcome, TestStep } from "@/api/admin/hooks/connectionHandlers";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { JsonBlock } from "@/components/ui/json";
import { Note } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { copyText } from "@/lib/copyLink";
import type { Tone } from "@/lib/status";
import { sayDateAndHour, sayCount } from "@/lib/values";
import { toAutomation } from "@/pages/automations/routes";
import { PERSONA } from "../handlers/draft";
import { HANDLER_KINDS, automationName, sayCondition, sayOperations, sayPersona, sayWho } from "../handlers/words";
import { InnerLink } from "../InnerLink";
import { Few } from "../parts";
import { differencesOf } from "./differences";
import { headOf, sayStep, STEPS } from "./outcome";

export interface Tested {
  call: TestCall;
  outcome: TestOutcome;
  /** `who` of the form. */
  who: string;
}

interface Props {
  tested: Tested;
  handlers: ConnectionHandler[];
  nameOf: (email: string) => string;
  /** The form was changed since. */
  stale: boolean;
  go: (path: string) => void;
}

const nameFor = (handlers: ConnectionHandler[]) => ({ id, script }: { id: string; script: string }) => {
  const h = handlers.find((x) => x.handler === id);
  return h ? automationName(h) : script;
};

function Step({ step: s, name, script, go }: { step: TestStep; name: string; script?: string; go: Props["go"] }) {
  const { word, tone } = STEPS[s.outcome];
  return (
    <li className="grid gap-0.5 border-b py-2 last:border-b-0">
      <span className="flex flex-wrap items-baseline justify-between gap-x-3">
        <span className="min-w-0 wrap-anywhere">
          {script ? <InnerLink to={toAutomation(script)} go={go}>{name}</InnerLink> : name}
          <span className="text-muted-foreground"> <span className="inline-block first-letter:uppercase">{HANDLER_KINDS[s.kind].one}</span>, {sayCount(s.ms)} ms</span>
        </span>
        <Status word={word} tone={tone} />
      </span>
      {sayStep(s) && <span className="wrap-anywhere text-muted-foreground">{sayStep(s)}</span>}
    </li>
  );
}

const WHY: Record<NonNullable<NotApplying["why"]>, (n: NotApplying, nameOf: Props["nameOf"]) => string> = {
  off: () => "It is turned off",
  operation: (n) => `Only for ${sayOperations(n.operations)}`,
  person: (n, nameOf) => `Only for ${sayWho({ personas: n.personas, users: n.users }, nameOf)}`,
  condition: (n) => (n.condition ? `Only when ${sayCondition(n.condition)}` : "Its conditions are not true"),
};

function Others({ others, name, nameOf }: { others: NotApplying[]; name: (n: NotApplying) => string; nameOf: Props["nameOf"] }) {
  const [open, setOpen] = useState(false);
  if (others.length === 0) return null;
  return (
    <div>
      <Button type="button" variant="link" className="px-0" aria-expanded={open} onClick={() => setOpen(!open)}>{others.length === 1 ? "1 handler does" : `${sayCount(others.length)} handlers do`} not work on this call</Button>
      {open && <ul aria-label="Handlers that do not work on this call">{others.map((n) => <li key={n.id} className="border-b py-1.5 last:border-b-0"><span className="wrap-anywhere">{name(n)}</span><span className="block text-muted-foreground wrap-anywhere">{WHY[n.why ?? "operation"](n, nameOf)}</span></li>)}</ul>}
    </div>
  );
}

function Answer({ call, outcome }: Pick<Tested, "call" | "outcome">) {
  if (outcome.result === undefined) return outcome.outcome === "runs" && call.result === undefined && Boolean(outcome.transforms) ? <Note>To see what the person gets, add an answer.</Note> : null;
  const changes = differencesOf(call.result, outcome.result);
  return (
    <section aria-label="What the person gets" className="grid gap-2">
      <h3 className="font-semibold">What the person gets</h3>
      {changes.length === 0 ? <p className="text-muted-foreground">Nothing was changed.</p> : <Few items={changes} few={20} label="Changes" idOf={(c) => c.where}>{(c) => <li className="wrap-anywhere"><b>{c.where}</b> {c.says}</li>}</Few>}
      <JsonBlock title="The answer" value={outcome.result} />
    </section>
  );
}

function sayCall({ call, outcome, who }: Tested, nameOf: Props["nameOf"]): string {
  const name = who.startsWith(PERSONA) ? sayPersona(who.slice(PERSONA.length)) : [nameOf(who), outcome.persona && sayPersona(outcome.persona)].filter(Boolean).join(", ");
  return `${outcome.operation || call.tool}, by ${name}, ${call.at ? `on ${sayDateAndHour(new Date(call.at))}` : "now"}`;
}

const Head = ({ tone, title, lines }: { tone: Tone; title: string; lines: string[] }) => (
  <div className="grid gap-1">
    <h3 className="font-semibold"><Status word={title} tone={tone} /></h3>
    {lines.map((line) => <p key={line} className="wrap-anywhere">{line}</p>)}
  </div>
);

/** What the handlers would do with the call, step by step (#3464). */
export function TestResult({ tested, handlers, nameOf, stale, go }: Props) {
  const { outcome } = tested;
  const name = nameFor(handlers);
  const steps = outcome.handlers ?? [];
  const head = headOf(outcome, name, nameOf);
  const lines: ReactNode = steps.length > 0 && (
    <section aria-label="Step by step">
      <h3 className="font-semibold">Step by step</h3>
      <Few items={steps} few={12} label="Steps" idOf={(s) => s.id}>{(s) => <Step step={s} name={name(s)} script={handlers.find((h) => h.handler === s.id)?.script_id} go={go} />}</Few>
    </section>
  );
  const copied = [head.title, ...head.lines, sayCall(tested, nameOf), ...steps.map((s) => `${name(s)}: ${STEPS[s.outcome].word}. ${sayStep(s)}`)].join("\n");
  return (
    <SectionCard title="What would happen" action={<Button type="button" variant="outline" aria-label="Copy the result" onClick={() => void copyText(copied, "result")}><Copy aria-hidden />Copy</Button>}>
      <div className="grid gap-3">
        {stale && <Note>The call was changed since this test. Test it again.</Note>}
        <Head {...head} />
        <p className="text-muted-foreground wrap-anywhere">{sayCall(tested, nameOf)}</p>
        {outcome.person_known === false && <Note tone="warn" title="Nobody in the portal has this address.">The test took it as a person without a persona.</Note>}
        {lines}
        <Answer {...tested} />
        <Others others={outcome.not_applying ?? []} name={name} nameOf={nameOf} />
        <p className="text-muted-foreground">The test looks at the handlers only. It does not check if the persona may make this call. Watches were not run.</p>
      </div>
    </SectionCard>
  );
}
