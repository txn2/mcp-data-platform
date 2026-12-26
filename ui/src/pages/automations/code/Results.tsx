import type { Checked, HandlerApproval, SavedCode, Tried, TriedForm } from "@/api/automations/code";
import { Button } from "@/components/ui/button";
import { CopyLine } from "@/components/ui/code";
import { ItemLink, When } from "@/components/ui/values";
import { listed } from "@/lib/scheduleWords";
import { plural, sayCount } from "@/lib/values";
import { usePeople } from "../parts/useYou";
import type { One } from "../page/useOne";
import { linkTo } from "../routes";
import { lineIn, sayRights, withoutPlace } from "./codeWords";
import { Differences } from "./Differences";
import { TriedParts } from "./TriedParts";
import type { Outcome } from "./useCode";

// The words of each result: of a check, of a save, and of a try.

function sayTests({ tests }: Checked): string {
  const n = tests?.passed ?? 0;
  if (n === 0) return "There are no tests.";
  const pass = n === 1 ? "The test passes." : n === 2 ? "Both tests pass." : `All ${sayCount(n)} tests pass.`;
  const percent = tests?.coverage?.percent;
  return percent === undefined ? pass : `${pass} ${n === 1 ? "It reaches" : "They reach"} ${percent}% of the code.`;
}

const orNone = (names: string[] = [], open = false) => (names.length === 0 ? (open ? "Selected by the code during the run" : "None") : `${names.join(", ")}${open ? ", and others selected by the code" : ""}`);

function Uses({ checked: c, library }: { checked: Checked; library: boolean }) {
  const rows: [string, string][] = [
    ["Connections", orNone(c.connections, c.dynamic_connections)],
    ["Places it writes to", orNone(c.destinations, c.dynamic_destinations)],
    ["Libraries", orNone(c.libraries?.map((l) => `${l.name}, version ${l.version}`))],
  ];
  return (
    <section>
      <h4 className="font-semibold">What it uses</h4>
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1">
        {rows.filter(([name]) => !library || name === "Libraries").map(([name, text]) => <div key={name} className="contents"><dt className="text-muted-foreground">{name}</dt><dd className="min-w-0 wrap-anywhere">{text}</dd></div>)}
      </dl>
    </section>
  );
}

/** The check found nothing that keeps it from being saved. */
export function Good({ one, checked, dirty }: { one: One; checked: Checked; dirty: boolean }) {
  const { library } = one.row;
  const { differences = [] } = checked;
  return (
    <>
      <p>{sayTests(checked)}</p>
      {library && <p className="text-muted-foreground">Automations keep the version of the library that they load.</p>}
      {!library && dirty && differences.length === 0 && <p>With the data of the last runs, the result is the same as in version {sayCount(one.full.contract.version)}.</p>}
      {differences.length > 0 && (
        <section>
          <h4 className="font-semibold">What it does differently</h4>
          <Differences list={differences} />
          <p className="text-muted-foreground">You describe this change when you save.</p>
        </section>
      )}
      {dirty && !library && <p>{sayRights(one)}</p>}
      <Uses checked={checked} library={library} />
    </>
  );
}

function WhenRuns({ one: { row } }: { one: One }) {
  if (row.library) return <p>New automations can load it. The automations that use this library keep their version until you change it there.</p>;
  if (row.cannot_run) return <p>It does not run, for the reason at the top of this page.</p>;
  if (row.next_run_at) return <p>It runs for the first time <When at={row.next_run_at} />.</p>;
  return <p>{row.schedules.length > 0 || row.starts?.length ? "It runs the next time something starts it." : "It runs when someone starts it."}</p>;
}

type Shared = NonNullable<SavedCode["shared_code"]>[number];

function Exists({ shared: s }: { shared: Shared }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <p><code className="font-mono text-code">{s.function}</code> is also {s.library ? `in the library “${s.library}”.` : `in ${listed((s.scripts ?? []).map((n) => `“${n}”`))}.`} {s.load ? "With this line you can use that one and delete your copy:" : "To share one copy, move the function to a library."}</p>
      {s.load && <CopyLine title="The line" text={s.load} />}
    </div>
  );
}

/** "Calls keep version 3 until version 5 is approved." */
export const sayHeld = ({ version, running_version: runs }: HandlerApproval): string =>
  `${runs ? `Calls keep version ${sayCount(runs)}` : "It handles no calls"} until version ${sayCount(version)} is approved.`;

/** The handlers of calls do not run the new version yet. */
function Held({ one, of }: { one: One; of: HandlerApproval }) {
  const others = of.unapproved ?? [];
  const nameOf = usePeople(others.map((o) => o.by));
  const theirs = others.map(({ version, by }) => `version ${sayCount(version)} by ${nameOf(by)}`);
  const to = `/approvals/${encodeURIComponent(of.request ?? "")}`;
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <h4 className="font-semibold">{sayHeld(of)}</h4>
      <p className="wrap-anywhere">{theirs.length > 0 ? `It contains code that is not approved: ${listed(theirs)}. An administrator reads and approves it.` : "An administrator reads and approves it."}{" "}
        {of.request && <ItemLink name="Open the request" href={linkTo(to)} onOpen={() => one.go(to)} />}</p>
    </section>
  );
}

/** It is saved: when it runs, and what already exists. */
export function Saved({ one, saved }: { one: One; saved: SavedCode }) {
  const { shared_code: shared = [], shared_code_count: count = shared.length, handler_approval: calls } = saved;
  return (
    <>
      <WhenRuns one={one} />
      {calls && !calls.approved && <Held one={one} of={calls} />}
      {shared.length > 0 && (
        <section className="grid grid-cols-[minmax(0,1fr)] gap-2">
          <h4 className="font-semibold">{count === 1 ? "This function already exists" : `${sayCount(count)} functions already exist`}</h4>
          {shared.map((s) => <Exists key={s.function} shared={s} />)}
          {count > shared.length && <p className="text-muted-foreground">{plural(count - shared.length, "more function")} not shown.</p>}
        </section>
      )}
    </>
  );
}

const wentWrong = (tried: Tried | undefined) => tried !== undefined && tried.status !== "succeeded";

/** What became of a try, as a heading. */
export function sayTried(o: Extract<Outcome, { kind: "tried" | "form" }>): { tone: "ok" | "warn" | "bad"; title: string; stopped?: boolean } {
  const run = o.kind === "form" ? o.tried.run : o.tried;
  if (run?.refused_write) return { tone: "warn", title: "It stopped before it would write", stopped: true };
  if (wentWrong(run)) return { tone: "bad", title: "It failed" };
  if (o.kind === "form" && !o.tried.accepted) return { tone: "warn", title: "The form did not accept the answers" };
  return { tone: "ok", title: o.writes ? "It worked and wrote" : "It worked. Nothing was written" };
}

const Line = ({ line, onLine }: { line?: number; onLine: (line: number) => void }) => (line ? <Button type="button" variant="link" className="justify-self-start px-0" onClick={() => onLine(line)}>Line {sayCount(line)}</Button> : null);

interface TriedProps {
  tried: Tried;
  writes: boolean;
  onLine: (line: number) => void;
}

function Became({ tried, writes, onLine }: TriedProps) {
  const { error } = tried;
  if (tried.refused_write) {
    return (
      <div className="grid gap-1">
        <p>This step would change data. A test run does not change data unless you allow it.</p>
        <Line line={lineIn(error)} onLine={onLine} />
      </div>
    );
  }
  if (!wentWrong(tried)) return null;
  return (
    <div className="grid gap-1">
      <p className="font-semibold whitespace-pre-wrap wrap-anywhere">{withoutPlace(error)}</p>
      <Line line={lineIn(error)} onLine={onLine} />
      <p className="text-muted-foreground">{writes ? "What it wrote before that stays." : "Nothing was written."}</p>
    </div>
  );
}

export const TriedOne = (props: TriedProps) => <><Became {...props} /><TriedParts tried={props.tried} writes={props.writes} /></>;

/** What the form answered, and what its code did. */
export function FormTried({ form, writes, onLine }: { form: TriedForm; writes: boolean; onLine: (line: number) => void }) {
  const errors = Object.entries(form.errors ?? {});
  return (
    <>
      {form.accepted && form.confirmation && <div><h4 className="font-semibold">Message shown to the person</h4><p className="whitespace-pre-wrap wrap-anywhere">{form.confirmation}</p></div>}
      {form.accepted && form.redirect && <p className="wrap-anywhere">Then the page {form.redirect} opens.</p>}
      {errors.length > 0 && <ul className="list-disc pl-5 wrap-anywhere">{errors.map(([field, text]) => <li key={field}>{text}</li>)}</ul>}
      {form.run && <TriedOne tried={form.run} writes={writes} onLine={onLine} />}
    </>
  );
}
