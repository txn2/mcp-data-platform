import { useState } from "react";
import { CircleCheck } from "lucide-react";

import type { CheckAnswer, CheckedTool, Config } from "@/api/admin/hooks/connectionEditor";
import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { useSecrets } from "@/api/admin/hooks/secrets";
import { OpenFields } from "@/components/patterns/SaveBar";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import type { OpenField } from "@/components/ui/form";
import { Loading, Note } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import { sayPath } from "../settingNames";
import { secretsNamed } from "./config";
import { useEditor } from "./context";
import { KIND_WORDS } from "./kindWords";
import { NoCatalog } from "./NoCatalog";
import { troubleOf } from "./trouble";
import type { Check } from "./useCheck";

const SHOWN = 8;

/** The tools an MCP server offers, by the names they get in the portal. */
function Tools({ tools, name }: { tools: CheckedTool[]; name: string }) {
  const [all, setAll] = useState(false);
  if (tools.length === 0) return <Note tone="warn" title="No tools found.">You can save the connection, but it provides no tools to assistants. The user or key may not have permission to see them.</Note>;
  return (
    <div className="grid justify-items-start gap-1.5">
      <p>In the portal, their names start with <code className="font-mono text-code">{name}__</code>:</p>
      <ul className="grid w-full gap-1.5">
        {(all ? tools : tools.slice(0, SHOWN)).map((t) => (
          <li key={t.name} className="min-w-0"><code className="font-mono text-code wrap-anywhere">{t.name}</code>{t.description && <span className="line-clamp-2 text-xs text-muted-foreground">{t.description}</span>}</li>
        ))}
      </ul>
      {tools.length > SHOWN && !all && <Button type="button" variant="link" className="px-0" onClick={() => setAll(true)}>Show all {sayCount(tools.length)}</Button>}
    </div>
  );
}

const COUNTED: Partial<Record<ConnectionKind, [string, (answer: CheckAnswer) => unknown[] | null | undefined]>> = {
  trino: ["catalog", (a) => a.names?.catalogs],
  s3: ["bucket", (a) => a.names?.buckets],
  mcp: ["tool", (a) => a.tools],
};

function found(kind: ConnectionKind, answer: CheckAnswer): string {
  if (kind === "s3" && answer.names?.error) return "The service responds, but these keys have no permission to list buckets.";
  const [word, list] = COUNTED[kind] ?? [];
  const all = list?.(answer);
  return word && all ? `${plural(all.length, word)} found.` : "";
}

/** Whatever the other system said is shown as text. */
const Said = ({ text }: { text?: string }) => (text ? <p className="mt-1 text-xs">Response: <span className="font-mono wrap-anywhere">{text}</span></p> : null);

interface AnswerProps {
  kind: ConnectionKind;
  name: string;
  answer: CheckAnswer;
  config: Config;
}

const Works = ({ kind, name, answer, config }: AnswerProps) => (
  <>
    <p className="flex gap-1.5"><CircleCheck aria-hidden className="mt-0.5 size-4 shrink-0 text-ok" /><span><b>Connected.</b> {found(kind, answer)}</span></p>
    <NoCatalog kind={kind} config={config} />
    {kind === "mcp" && <Tools tools={answer.tools ?? []} name={name} />}
  </>
);

function Answer({ kind, name, answer, config }: AnswerProps) {
  if (answer.state === "works") return <Works kind={kind} name={name} answer={answer} config={config} />;
  if (answer.state === "enter_again") {
    return <Note tone="warn" title="The connection was not tested.">{answer.fields?.length ? `Missing: ${answer.fields.map((f) => sayPath(kind, f)).join(", ")}. See the message at each field.` : answer.detail}</Note>;
  }
  if (answer.state === "sign_in") return <Note title="Save the connection first.">After that, someone signs in once, and the connection can be tested.</Note>;
  if (answer.state === "waiting") return <Note tone="warn" title="The connection was not tested.">A secret has no value yet: {(answer.waiting_for ?? []).join(", ")}.</Note>;
  const trouble = troubleOf(kind, answer);
  return <Note tone="error" title={trouble.title}>{trouble.todo}<Said text={answer.error || answer.detail} /></Note>;
}

const bySomebody = (signedIn: boolean) => (signedIn ? "This connection requires a user sign-in. Save it, then test it on its page." : "Available after someone signs in.");

/** Why it cannot be tried before it is saved, or "". */
function useWhyNot(isNew: boolean): string {
  const { way, config, connection, moved } = useEditor();
  const secrets = useSecrets().data?.secrets ?? [];
  const named = secretsNamed(config);
  if (way === "person") return bySomebody(connection?.sign_in?.state === "ok" && !moved);
  if (secrets.some((s) => named.includes(s.name) && s.waiting)) return "Available after the secret has a value.";
  // A stored secret goes only to an address that is saved.
  return isNew && named.length > 0 ? "Secrets are sent only to a saved address. Save the connection, then test it on its page." : "";
}

const NotRun = ({ error }: { error: Error }) => <Note tone="error" title="The test could not be run.">{error.name === "ApiError" ? error.message : "Check your network connection."}</Note>;

/** Tries what is on the page, and says what is missing for it (#3470). */
export function CheckCard({ check, open, busy, isNew }: { check: Check; open: OpenField[]; busy: boolean; isNew: boolean }) {
  const { kind, name, config } = useEditor();
  const whyNot = useWhyNot(isNew);
  const { answer, running, error } = check;
  const stopped = busy || open.length > 0 || whyNot !== "";
  return (
    <SectionCard title="Test">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <p>{KIND_WORDS[kind].check} with the settings on this page. The settings are not saved, and no data is changed.</p>
        <div role="status" className="grid grid-cols-[minmax(0,1fr)] gap-2 empty:hidden">
          {running && <Loading label="Testing" />}
          {answer && <Answer kind={kind} name={name} answer={answer} config={config} />}
          {error && <NotRun error={error} />}
        </div>
        <div className="grid justify-items-start gap-1">
          <Button type="button" variant="outline" disabled={stopped} busy={running && "Testing…"} onClick={() => check.run()}>{check.done ? "Test again" : "Test"}</Button>
          {whyNot && <p className="text-xs text-muted-foreground">{whyNot}</p>}
        </div>
        <OpenFields title={isNew ? "Required for testing and saving:" : "Required:"} fields={open.filter((f) => f.needed)} />
        <OpenFields title="Needs correction:" fields={open.filter((f) => !f.needed)} />
      </div>
    </SectionCard>
  );
}
