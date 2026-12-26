import { useMemo, useState } from "react";
import { Plus, Trash2 } from "lucide-react";

import { useTools } from "@/api/admin/hooks";
import { useSaveText } from "@/api/admin/hooks/platformText";
import { HIDDEN_KEY, useHidingRules, type HidingRules } from "@/api/admin/hooks/tools";
import { changedSince } from "@/api/changes";
import { useName } from "@/api/portal/hooks/names";
import { Button, IconButton } from "@/components/ui/button";
import { Loading, NotLoaded, Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { When } from "@/components/ui/values";
import { whyNot } from "@/lib/discussion";
import { listed } from "@/lib/peopleWords";
import { plural } from "@/lib/values";
import { titleOf } from "../words";

const TITLE = "Hidden tool rules";
const NAMED = 4;

/** "crm__delete_*" fits every name that begins that way. */
function fits(rule: string, name: string): boolean {
  const parts = rule.split("*").map((p) => p.replace(/[.+?^${}()|[\]\\]/g, "\\$&"));
  return new RegExp(`^${parts.join(".*")}$`).test(name);
}

/** The tools a name or rule hides, by the names people read. */
const sayHides = (names: string[]) => {
  if (names.length === 0) return "No matching tools.";
  if (names.length === 1) return `Hides “${names[0]}”`;
  const shown = names.length > NAMED ? [...names.slice(0, NAMED - 1), plural(names.length - NAMED + 1, "other")] : names;
  return `Hides ${plural(names.length, "tool")}: ${listed(shown)}`;
};

type Named = { name: string; title: string };
const fitting = (rule: string, tools: Named[]) => tools.filter((t) => fits(rule, t.name)).map(titleOf);

function Rule({ rule, names, onRemove }: { rule: string; names: string[]; onRemove?: () => void }) {
  return (
    <li className="flex items-start gap-2 border-t py-2 first:border-t-0">
      <span className="min-w-0 flex-1"><code className="text-code font-semibold wrap-anywhere">{rule}</code><span className="block text-muted-foreground wrap-anywhere">{sayHides(names)}</span></span>
      {onRemove && <IconButton label={`Remove ${rule}`} onClick={onRemove}><Trash2 aria-hidden /></IconButton>}
    </li>
  );
}

/** One more name or rule, with the tools it would hide said while it is typed. */
function AddRule({ rules, tools, onAdd }: { rules: string[]; tools: Named[]; onAdd: (rule: string) => void }) {
  const [text, setText] = useState("");
  const rule = text.trim();
  const add = () => {
    if (!rule || rules.includes(rule)) return;
    onAdd(rule);
    setText("");
  };
  return (
    <div className="grid gap-2">
      <TextField
        label="Tool name or pattern"
        code
        value={text}
        onChange={setText}
        help={rule ? sayHides(fitting(rule, tools)) : "Enter the name of a tool, or a pattern such as crm__delete_* to match all names that start with the same text."}
        check={(v) => (rules.includes(v.trim()) ? "This rule already exists." : "")}
      />
      <Button type="button" variant="outline" className="justify-self-start" onClick={add} disabled={!rule}><Plus aria-hidden />Add</Button>
    </div>
  );
}

function SavedLast({ by, at }: { by?: string; at?: string }) {
  const name = useName(by);
  return at ? <p className="text-muted-foreground">Last changed by {name || by || "unknown"}, <When at={at} /></p> : null;
}

/** What was added and removed here, on top of the rules as they are saved. */
interface Changes {
  added: string[];
  removed: string[];
}

function List({ data, changes: { added, removed }, onChange }: { data: HidingRules; changes: Changes; onChange: (next: Changes) => void }) {
  const { data: known } = useTools();
  const tools = useMemo(() => [...new Map(known?.tools.map((t) => [t.name, { name: t.name, title: t.title ?? "" }])).values()], [known]);
  const rules = [...data.rules.filter((r) => !removed.includes(r.rule)).map((r) => ({ rule: r.rule, names: r.tools.map(titleOf) })), ...added.map((rule) => ({ rule, names: fitting(rule, tools) }))];
  const add = (rule: string) => onChange(removed.includes(rule) ? { added, removed: removed.filter((r) => r !== rule) } : { added: [...added, rule], removed });
  const remove = (rule: string) => onChange(added.includes(rule) ? { added: added.filter((r) => r !== rule), removed } : { added, removed: [...removed, rule] });
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
      <p>Assistants cannot see tools that match this list. This does not block the tools.</p>
      {rules.length === 0 ? <p>No rules. All tools are visible.</p> : <ul aria-label={TITLE}>{rules.map((r) => <Rule key={r.rule} {...r} onRemove={() => remove(r.rule)} />)}</ul>}
      <AddRule rules={rules.map((r) => r.rule)} tools={tools} onAdd={add} />
      <SavedLast by={data.changed_by} at={data.changed_at} />
    </div>
  );
}

function OfFile({ rules, only }: HidingRules) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
      <p>The rules are set in the configuration file of the server and cannot be changed here.</p>
      {rules.length > 0 && <ul aria-label={TITLE}>{rules.map((r) => <Rule key={r.rule} rule={r.rule} names={r.tools.map(titleOf)} />)}</ul>}
      {only.length > 0 && <div><h3 className="font-semibold">Only these tools are visible</h3><ul>{only.map((r) => <li key={r} className="py-0.5"><code className="text-code wrap-anywhere">{r}</code></li>)}</ul></div>}
      {rules.length + only.length === 0 && <p>All tools are visible.</p>}
    </div>
  );
}

/** Saves the rules with what was changed here. What somebody else saved meanwhile stays. */
function useSaving(data: HidingRules | undefined, changes: Changes, onRead: () => Promise<unknown>, onClose: () => void) {
  const [failure, setFailure] = useState<React.ReactNode>(null);
  const save = useSaveText(HIDDEN_KEY);
  const submit = async () => {
    if (!data) return;
    setFailure(null);
    const was = data.rules.map((r) => r.rule);
    const next = [...was.filter((r) => !changes.removed.includes(r)), ...changes.added.filter((r) => !was.includes(r))];
    try {
      await save.mutateAsync({ value: JSON.stringify(next), now: JSON.stringify(was), version: data.version, said: "The rules were saved" });
      onClose();
    } catch (e) {
      if (!changedSince(e)) return setFailure(<Note tone="error" title="The rules could not be saved.">{whyNot(e)}</Note>);
      await onRead().catch(() => undefined);
      setFailure(<Note tone="warn" title="Another person also changed the rules.">The list now includes both sets of changes. Check it, then save again.</Note>);
    }
  };
  return { submit, failure, saving: save.isPending };
}

/** The names and rules that hide tools from assistants, read and changed together (#3441). */
export function HidingRulesSheet({ onClose }: { onClose: () => void }) {
  const { data, isError, refetch } = useHidingRules();
  const [changes, setChanges] = useState<Changes>({ added: [], removed: [] });
  const { submit, failure, saving } = useSaving(data, changes, refetch, onClose);
  const dirty = changes.added.length + changes.removed.length > 0;
  const buttons = data && !data.read_only
    ? <><Button type="button" variant="outline" disabled={saving} onClick={onClose}>Cancel</Button><Button type="submit" busy={saving && "Saving…"} disabled={!dirty}>Save</Button></>
    : <Button type="button" onClick={onClose}>Close</Button>;
  return (
    <Sheet open onClose={onClose} title={TITLE} dirty={dirty} busy={saving} onSubmit={() => void submit()} failure={failure} footer={buttons}>
      {!data && (isError ? <NotLoaded small what="The rules" onRetry={() => void refetch()} /> : <Loading />)}
      {data?.read_only && <OfFile {...data} />}
      {data && !data.read_only && <List data={data} changes={changes} onChange={setChanges} />}
    </Sheet>
  );
}
