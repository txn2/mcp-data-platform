import { useState } from "react";
import { Activity } from "lucide-react";
import { useMutation } from "@tanstack/react-query";

import { readCall, useRecentCalls } from "@/api/admin/hooks/connectionHandlers";
import { callTool, type ServerTool, type TryAnswer } from "@/api/admin/hooks/enrichmentRules";
import { useNames } from "@/api/portal/hooks/names";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import type { PickItem } from "@/lib/picker";
import { sayWhen } from "@/lib/values";
import { objectProblem } from "../testcall/draft";
import { readArguments } from "./fields";
import type { RuleDraft } from "./draft";
import { bareTool } from "./words";

interface Props {
  connection: string;
  tool: ServerTool;
  d: RuleDraft;
  set: (part: Partial<RuleDraft>) => void;
  /** A test was asked for without an answer. */
  missing: boolean;
}

/** The answer of a tool as a rule gets it: the object, or the text that holds one. */
function answerOf(a: TryAnswer): string {
  if (a.structured !== undefined && a.structured !== null) return JSON.stringify(a.structured, null, 2);
  const text = a.content?.find((c) => c.type === "text")?.text ?? "";
  try {
    return JSON.stringify(JSON.parse(text), null, 2);
  } catch {
    return text;
  }
}

const answerProblem = (text: string): string => (/^\s*[[{]/.test(text) ? objectProblem(text, "the response").replace(/^Write.*/, "") : "This response is plain text. Rules can add data only to JSON responses.");

/** The arguments of a call that somebody made. */
function RecentCalls({ connection, tool, onTake }: { connection: string; tool: string; onTake: (args: string, from: string) => void }) {
  const read = useRecentCalls({ kind: "mcp", name: connection }, tool);
  const calls = (read.data?.items ?? []).filter((c) => c.tool === tool && c.values_kept);
  const names = useNames(calls.map((c) => c.person));
  const nameOf = (person: string) => names[person.toLowerCase()] ?? person;
  const [failed, setFailed] = useState("");
  if (calls.length === 0) return null;
  const take = async (id: string | null) => {
    const call = calls.find((c) => c.id === id);
    if (!call) return;
    setFailed("");
    try {
      const { connection: _connection, ...args } = (await readCall(call.id)) ?? {};
      onTake(JSON.stringify(args, null, 2), `${nameOf(call.person)}, ${sayWhen(new Date(call.at))}`);
    } catch (e) {
      setFailed(`This call could not be loaded: ${(e as Error).message}`);
    }
  };
  return (
    <>
      <PickOneField
        label="Copy from a recent call"
        source={{ word: ["call", "calls"], placeholder: "Search calls of the last 7 days", items: calls.map((c): PickItem => ({ id: c.id, name: c.line || "Without arguments", detail: `${nameOf(c.person)}, ${sayWhen(new Date(c.at))}`, icon: Activity })) }}
        value={null}
        onChange={(id) => void take(id)}
      />
      {failed && <Note tone="error">{failed}</Note>}
    </>
  );
}

function useGetting({ tool, d, set }: Props) {
  return useMutation({
    mutationFn: async () => {
      const answer = await callTool(tool.name, readArguments(d.args));
      if (answer.outcome !== "worked") throw new Error(answer.message || "The tool returned an error.");
      return answerOf(answer);
    },
    onSuccess: (answer) => set({ answer }),
  });
}

/** Runs the tool for a real answer. One that may change something asks first, one that does is not run. */
function GetAnswer(props: Props) {
  const { connection, tool, d } = props;
  const get = useGetting(props);
  const [asking, setAsking] = useState(false);
  const name = bareTool(connection, tool.name);
  if (tool.effect === "changes" || tool.effect === "adds") return <Note title={`${name} changes data, so the portal does not run it to get a sample.`}>Paste a response.</Note>;
  const unsure = tool.effect === "unstated";
  const run = () => { setAsking(false); get.mutate(); };
  return (
    <>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <Button type="button" variant="outline" busy={get.isPending && "Loading…"} onClick={() => (unsure ? setAsking(true) : run())}>{d.answer.trim() ? "Get a new response" : `Get response${unsure ? "…" : ""}`}</Button>
        <span className="text-muted-foreground wrap-anywhere">This runs {name} on {connection}.{unsure && " This tool does not state whether it changes data."}</span>
      </div>
      {get.error && <Note tone="error" title={`${connection} did not return a response.`}>Error: {get.error.message}. Check the arguments, or paste a response.</Note>}
      <ConfirmDialog open={asking} onOpenChange={setAsking} title="Run this tool?" description={<>{name} runs on {connection} with these arguments. <b>This tool does not state whether it changes data.</b> If it does, the real data is changed.</>} confirmLabel="Run" destructive={false} onConfirm={run} />
    </>
  );
}

/** A sample answer, to choose fields from and to test with. It is not saved with the rule. */
export function SampleFields(props: Props) {
  const { connection, tool, d, set, missing } = props;
  const [from, setFrom] = useState("");
  const [paste, setPaste] = useState(false);
  const changes = tool.effect === "changes" || tool.effect === "adds";
  const shows = paste || changes || missing || d.answer.trim() !== "";
  return (
    <section aria-label="Sample response" className="grid gap-3 rounded-md border p-3">
      <div><h3 className="font-semibold">Sample response</h3><p className="text-muted-foreground">The sample is used for the field list below and for the test. It is not saved with the rule.</p></div>
      <RecentCalls connection={connection} tool={tool.name} onTake={(args, who) => { set({ args, answer: "" }); setFrom(who); }} />
      {from && <p role="status" className="text-muted-foreground">The arguments were copied from the call by {from}.</p>}
      <TextAreaField label="Arguments" code rows={3} max={50_000} value={d.args} onChange={(args) => set({ args })} check={(v) => objectProblem(v, "the arguments")} />
      <GetAnswer {...props} />
      {shows
        ? <TextAreaField label="Response" code rows={9} max={200_000} value={d.answer} onChange={(answer) => set({ answer })} check={answerProblem} error={missing && !d.answer.trim() ? (changes ? "Paste a sample response for the test." : "Get a sample response for the test, or paste one.") : undefined} />
        : <div><Button type="button" variant="link" className="px-0" onClick={() => setPaste(true)}>Paste a response instead</Button></div>}
    </section>
  );
}
