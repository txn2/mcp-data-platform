import { useEffect, useRef, useState } from "react";
import { ArrowLeft, Play, Wrench } from "lucide-react";
import { useMutation } from "@tanstack/react-query";

import { addRule, changeRule, readRules, tryRule, useRuleChange, useServerTools, type EnrichmentRule, type RuleInput, type ServerTool } from "@/api/admin/hooks/enrichmentRules";
import { useName } from "@/api/portal/hooks/names";
import { useSavedFirst } from "@/components/patterns/SavedFirst";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { SegmentField, SwitchField } from "@/components/ui/choice-field";
import { Form } from "@/components/ui/form";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { NotLoaded, Note } from "@/components/ui/say";
import { TextField } from "@/components/ui/text-field";
import { When } from "@/components/ui/values";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { inBase } from "@/lib/inApp";
import type { PickSource } from "@/lib/picker";
import { usePeopleSource } from "@/lib/pickerPeople";
import { toast } from "@/lib/toast";
import { useAuthStore } from "@/stores/auth";
import { fieldItems, itemOf, namesIn, readArguments, readJson, typedField } from "./fields";
import { draftOf, emptyRule, nameOf, savedWith, sentOf, testedWith, theirRule, type RuleDraft } from "./draft";
import { LookupFields } from "./LookupFields";
import { RuleResult } from "./RuleResult";
import { SampleFields } from "./SampleFields";
import { bareTool, troubleOf } from "./words";

interface Props {
  connection: string;
  rules: EnrichmentRule[];
  rule?: EnrichmentRule;
  /** What a copy begins with. */
  copy?: EnrichmentRule;
  back: string;
  go: (path: string) => void;
}

const EFFECTS: Record<ServerTool["effect"], string> = { reads: "Read-only", adds: "Changes data", changes: "Changes data", unstated: "Unknown effect" };

function useToolSource(connection: string): { source: PickSource; tools?: ServerTool[] } {
  const { data, isPending, isError, refetch } = useServerTools(connection);
  return {
    tools: data,
    source: {
      word: ["tool", "tools"], placeholder: "Search tools of this connection", loading: isPending, failed: isError, onRetry: () => void refetch(),
      items: data?.map((t) => ({ id: t.name, name: bareTool(connection, t.name), detail: t.description, group: EFFECTS[t.effect], icon: Wrench })),
      whenEmpty: "No tools yet. Load them on the Tools tab.",
    },
  };
}

const copyOf = (r: EnrichmentRule): RuleDraft => ({ ...draftOf(r), name: `${nameOf(r).slice(0, 190)} (copy)`, as: `${(r.merge_strategy.path ?? "").slice(0, 98)}_2`, on: false });

/** Two rules that add under one name, or a name that the answer has already. */
function nameTrouble(d: RuleDraft, { rules, rule }: Pick<Props, "rules" | "rule">): string {
  const name = d.as.trim();
  if (!name) return "";
  const answer = readJson(d.answer);
  if (answer && typeof answer === "object" && !Array.isArray(answer) && name in answer) return `The response already contains “${name}”. The rule overwrites it.`;
  const twin = rules.find((r) => r.id !== rule?.id && r.tool_name === d.tool && r.merge_strategy.path === name);
  return twin ? `“${nameOf(twin)}” also uses “${name}”. One rule overwrites the data of the other.` : "";
}

function WhenFields({ d, set }: { d: RuleDraft; set: (part: Partial<RuleDraft>) => void }) {
  const items = fieldItems(readJson(d.answer));
  return (
    <>
      <SegmentField label="Condition" value={d.when} onChange={(when) => set({ when: when as RuleDraft["when"] })} options={[{ value: "always", label: "All responses" }, { value: "fields", label: "Only with specific fields" }]} />
      {d.when === "fields" && (
        <PickManyField
          label="Required fields" required max={20} missing="Choose at least one field, or choose “All responses”." help="The response must contain all of these fields, with any value."
          source={{ word: ["field", "fields"], placeholder: "Search fields, or enter one", items, accept: typedField, hint: "You can also enter a field name, such as store.id or items[0].name." }}
          known={d.fields.map((id) => items.find((i) => i.id === id) ?? itemOf(id))} value={d.fields} onChange={(fields) => set({ fields })}
        />
      )}
    </>
  );
}

const usesPerson = (d: RuleDraft) => d.adds === "query" && namesIn(d.sql).some((n) => d.values[n] === "u:email");

/** Trying the rule on the sample, without saving it. */
function useTrying(connection: string, d: RuleDraft, who: string) {
  const result = useRef<HTMLDivElement>(null);
  const test = useMutation({
    mutationFn: () => tryRule(connection, { rule: { ...sentOf(d), name: d.name.trim() || "Test" }, args: readArguments(d.args), response: readJson(d.answer), user: { id: who, email: who } }),
    onSuccess: () => result.current?.focus(),
  });
  const [at, setAt] = useState("");
  const [missing, setMissing] = useState(false);
  const run = () => {
    setMissing(!d.answer.trim());
    if (!d.answer.trim()) return;
    setAt(testedWith(d));
    test.mutate();
  };
  return { test, run, missing, result, stale: Boolean(test.data) && at !== testedWith(d) };
}

const versionOf = (rule?: EnrichmentRule) => rule?.version ?? "";
const GONE = Object.assign(new Error("deleted"), { status: 404 });

/** Saving the rule. It goes with the version that the form began with, however often the list is read again meanwhile. */
function useSaving({ connection, rule, back, go }: Props, d: RuleDraft, dirty: boolean, take: (d: RuleDraft) => void) {
  const change = useRuleChange(connection);
  const [saved, setSaved] = useState(false);
  const [failed, setFailed] = useState<Error | null>(null);
  useUnsavedChangesGuard(dirty && !saved);
  // The question about leaving is gone first.
  useEffect(() => { if (saved) go(back); }, [saved, go, back]);
  const { based, caught, note } = useSavedFirst<{ version: string; draft: RuleDraft }>({
    start: { version: versionOf(rule), draft: rule ? draftOf(rule) : d },
    read: async () => {
      const now = (await readRules(connection)).find((r) => r.id === rule?.id);
      if (!now) throw GONE;
      return { version: versionOf(now), draft: draftOf(now) };
    },
    differ: (was, theirs) => theirRule(was.draft, theirs.draft),
    onTheirs: (theirs) => take(theirs.draft),
  });
  const save = async () => {
    const input: RuleInput = sentOf(d, rule);
    setFailed(null);
    try {
      await change.mutateAsync(() => (rule ? changeRule(connection, { id: rule.id, version: based.version }, input) : addRule(connection, input)));
      toast({ text: `The rule was ${rule ?  "saved" : "added"}. ${d.on ? "It applies from the next response." : "It is off."}` });
      setSaved(true);
    } catch (error) {
      const why = await caught(error).then((clash) => (clash ? null : error), (gone: unknown) => gone);
      setFailed(why as Error | null);
    }
  };
  return { save: () => void save(), busy: change.isPending, error: failed, clash: note };
}

function sayFailure(error: Error): string {
  if ((error as { status?: number }).status === 404) return "This rule was deleted by another person. Save it as a new rule.";
  return `The rule could not be saved: ${error.message}`;
}

function Changed({ rule }: { rule: EnrichmentRule }) {
  const by = rule.updated_by || rule.created_by || "";
  const name = useName(by);
  return rule.updated_at ? <p className="text-muted-foreground">Last changed <When at={rule.updated_at} />{by && ` by ${name}`}</p> : null;
}

/** One rule: when it applies, what it looks up, and trying it before anybody gets it (#3466). */
export function RuleForm(props: Props) {
  const { connection, rule, copy, back, go } = props;
  const [start] = useState(() => (rule ? draftOf(rule) : copy ? copyOf(copy) : emptyRule()));
  const [d, setD] = useState(start);
  const me = useAuthStore((s) => s.user?.email ?? "");
  const [who, setWho] = useState(me);
  const set = (part: Partial<RuleDraft>) => setD((now) => ({ ...now, ...part }));
  const { save, busy, error, clash } = useSaving(props, d, savedWith(d) !== savedWith(start), (theirs) => set({ ...theirs, args: d.args, answer: d.answer }));
  const trying = useTrying(connection, d, who);
  const { test } = trying;
  return (
    <div className="grid gap-3">
      <div>
        <Button asChild variant="link" className="px-0"><a href={inBase(back)} onClick={(e) => { e.preventDefault(); go(back); }}><ArrowLeft aria-hidden />All rules</a></Button>
        <h2 className="text-lg font-semibold wrap-anywhere">{rule ? nameOf(rule) : "Add rule"}</h2>
        {rule && <Changed rule={rule} />}
      </div>
      <div className="grid items-start gap-3 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <SectionCard title="Rule">
          <RuleFields {...props} d={d} set={set} who={who} setWho={setWho} missing={trying.missing} onSave={save}>
            {clash}
            {error && <Note tone="error">{sayFailure(error)}</Note>}
            <div className="flex flex-wrap gap-2">
              <Button type="submit" busy={busy && "Saving…"}>{rule ? "Save" : "Add rule"}</Button>
              <Button type="button" variant="outline" busy={test.isPending && "Testing…"} disabled={!d.tool} onClick={trying.run}><Play aria-hidden />Test</Button>
              <Button type="button" variant="outline" onClick={() => go(back)}>Cancel</Button>
            </div>
          </RuleFields>
        </SectionCard>
        <div ref={trying.result} tabIndex={-1} className="min-w-0 outline-none">
          <RuleResult trial={test.data} d={d} stale={trying.stale}>{test.error && <NotLoaded small what="The test" still={test.error.message} onRetry={trying.run} />}</RuleResult>
        </div>
      </div>
    </div>
  );
}

function WhoCalls({ who, setWho }: { who: string; setWho: (email: string) => void }) {
  const people = usePeopleSource();
  const name = useName(who);
  return <PickOneField label="Caller for the test" help="The rule uses the email address of this person." source={people} known={who ? [{ id: who, name: name ?? who, email: who }] : []} value={who || null} onChange={(id) => setWho(id ?? "")} />;
}

interface FieldsProps extends Props {
  d: RuleDraft;
  set: (part: Partial<RuleDraft>) => void;
  who: string;
  setWho: (email: string) => void;
  missing: boolean;
  onSave: () => void;
  children: React.ReactNode;
}

function RuleFields({ connection, rules, rule, d, set, who, setWho, missing, onSave, children }: FieldsProps) {
  const { source, tools } = useToolSource(connection);
  const tool = tools?.find((t) => t.name === d.tool);
  const wrong = rule && troubleOf(rule, [], connection);
  const taken = nameTrouble(d, { rules, rule });
  return (
    <Form onSubmit={onSave}>
      {wrong && <Note tone="warn" title={wrong.title}>{wrong.text}</Note>}
      <PickOneField label="Tool" required missing="Choose a tool." help="The rule applies to responses of this tool." source={source} known={d.tool ? [{ id: d.tool, name: bareTool(connection, d.tool), icon: Wrench }] : []} value={d.tool} onChange={(next) => set({ tool: next, answer: "", args: "{}" })} />
      {tool && <SampleFields key={tool.name} connection={connection} tool={tool} d={d} set={set} missing={missing} />}
      <WhenFields d={d} set={set} />
      <LookupFields d={d} set={set} />
      {usesPerson(d) && <WhoCalls who={who} setWho={setWho} />}
      <Note title="Everyone who can use this tool sees the added information,">even if their persona has no access to it. The lookup uses the permissions of the portal.</Note>
      <TextField label="Name in the response" required missing="Enter a name, such as store." max={100} code help="The name of the field that contains the added information." value={d.as} onChange={(as) => set({ as })} check={(v) => (/^[A-Za-z_][\w-]*$/.test(v.trim()) ? "" : "Start with a letter. Use only letters, numbers, _ and -.")} />
      {taken && <Note tone="warn">{taken}</Note>}
      <TextField label="Rule name" required missing="Enter a name, such as “Store of the event”." max={200} value={d.name} onChange={(name) => set({ name })} />
      <SwitchField label="Turn on" help="It applies from the next response." value={d.on} onChange={(on) => set({ on })} />
      {children}
    </Form>
  );
}
