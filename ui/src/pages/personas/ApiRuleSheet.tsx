import * as React from "react";
import { Plug, Route } from "lucide-react";

import type { APIRouteRule } from "@/api/admin/types";
import { Button } from "@/components/ui/button";
import { ChecksField, RadioField, SegmentField } from "@/components/ui/choice-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import type { PickSource } from "@/lib/picker";
import { isPlain } from "@/lib/rule";
import { readPattern } from "@/lib/rulePattern";
import { plural, sayCount } from "@/lib/values";
import { besides, covers, differenceFor, isDeny, isFor, nameOfOperation, namesOneCall, readingMethods, ruleKey, rulesFor, wrongPath, type Api, type Operation } from "./apiRules";

const REST = ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"].map((m) => ({ value: m, label: m }));
const GRAPHQL = [{ value: "QUERY", label: "Queries" }, { value: "MUTATION", label: "Changes" }];

interface Draft {
  connection: string | null;
  action: "allow" | "deny";
  what: "all" | "read" | "some";
  methods: string[];
  where: "all" | "some";
  paths: string[];
}

const isReading = (methods: string[]) => ["GET,HEAD", "QUERY"].includes(methods.join(","));
const whatOf = (methods: string[]): Draft["what"] => (isReading(methods) ? "read" : "some");

const NEW: Draft = { connection: null, action: "allow", what: "all", methods: [], where: "all", paths: [] };

function draftOf(rule: APIRouteRule | undefined, connection: string | undefined): Draft {
  if (!rule) return { ...NEW, connection: connection ?? null };
  const { methods = [], paths = [] } = rule;
  return { connection: rule.connection, action: isDeny(rule) ? "deny" : "allow", what: methods.length ? whatOf(methods) : "all", methods, where: paths.length ? "some" : "all", paths };
}

const aboutOf = (d: Draft, apis: Api[]) => (d.connection ? apis.filter((a) => isFor({ connection: d.connection! }, a.name)) : []);

function ruleOf(d: Draft, apis: Api[]): APIRouteRule {
  const rule: APIRouteRule = { connection: d.connection ?? "", action: d.action };
  if (d.what === "read") rule.methods = readingMethods(aboutOf(d, apis));
  if (d.what === "some") rule.methods = d.methods;
  if (d.where === "some") rule.paths = d.paths;
  return rule;
}

const isWhole = (d: Draft) => Boolean(d.connection) && (d.what !== "some" || d.methods.length > 0) && (d.where === "all" || d.paths.length > 0);

/** A name or a pattern such as shop*, in one word. */
const wrongName = (text: string) => /[\s,]/.test(text) || Boolean(readPattern(text).wrong);

function connectionSource(apis: Api[], off: string[]): PickSource {
  const detail = (text: string) => {
    if (!isPlain(text)) return "A pattern";
    return off.includes(text) ? "The persona may not use this connection" : "There is no connection with this name";
  };
  return {
    word: ["connection", "connections"],
    placeholder: "Choose one, or type a pattern such as shop*",
    items: apis.map((a) => ({ id: a.name, name: a.name, detail: a.operations.length ? plural(a.operations.length, "operation") : "Its operations are not known", icon: Plug })),
    accept: (text) => (wrongName(text.trim()) ? null : { id: text.trim(), name: text.trim(), detail: detail(text.trim()), icon: Plug }),
    hint: "A name has no spaces or commas.",
    oneWord: true,
  };
}

function pathSource(apis: Api[]): PickSource {
  const paths = [...new Set(apis.flatMap((a) => a.operations.map((o) => o.path)))];
  return {
    word: ["path", "paths"],
    placeholder: "Choose, or type one such as /orders/*",
    items: paths.map((p) => ({ id: p, name: p, icon: Route })),
    accept: (text) => (wrongPath(text.trim()) ? null : { id: text.trim(), name: text.trim(), icon: Route }),
    hint: "A path starts with a slash, such as /orders/*. It has no spaces or commas.",
    oneWord: true,
  };
}

interface RuleSheetProps {
  apis: Api[];
  off: string[];
  rules: APIRouteRule[];
  /** The one that is changed. Without it a new one is added. */
  rule?: APIRouteRule;
  /** Where a new one starts. */
  connection?: string;
  onClose: () => void;
  onRules: (rules: APIRouteRule[]) => void;
}

/** Adds or changes one rule, and says what it opens and closes before it is in the list. */
export function ApiRuleSheet({ apis, off, rules, rule, connection, onClose, onRules }: RuleSheetProps) {
  const [start] = React.useState(() => draftOf(rule, connection));
  const [d, setD] = React.useState(start);
  const set = (part: Partial<Draft>) => setD({ ...d, ...part });
  const about = aboutOf(d, apis);
  const next = ruleOf(d, apis);
  const others = rules.filter((r) => r !== rule);
  const there = isWhole(d) && others.some((r) => ruleKey(r) === ruleKey(next));
  const added = besides(others, next, apis);
  return (
    <Sheet
      open
      title={rule ? "Change the rule" : "Add a rule"}
      onClose={onClose}
      dirty={d !== start}
      onSubmit={() => { if (!there) onRules([...others, ...added, next]); }}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">{rule ? "Change" : "Add"}</Button></>}
    >
      <PickOneField label="Connection" required missing="Choose a connection." source={connectionSource(apis, off)} value={d.connection} onChange={(id) => set({ connection: id })} error={there ? "This rule is there already." : ""} />
      <RadioField label="What it does" value={d.action} onChange={(action) => set({ action })} options={[{ value: "allow", label: "Allow" }, { value: "deny", label: "Deny", help: "It wins over every rule that allows." }]} />
      <SegmentField label="What may be done" value={d.what} onChange={(what) => set({ what })} options={[{ value: "all", label: "Everything" }, { value: "read", label: "Only reading" }, { value: "some", label: "Chosen methods" }]} />
      {d.what === "some" && <ChecksField label="Methods" required value={d.methods} onChange={(methods) => set({ methods })} options={methodsFor(about)} />}
      <SegmentField label="Where" value={d.where} onChange={(where) => set({ where })} options={[{ value: "all", label: "Every path" }, { value: "some", label: "Chosen paths" }]} />
      {d.where === "some" && (
        <PickManyField label="Paths" required missing="Choose or type a path." max={50} source={pathSource(about)} help="* stands for one part of a path: /orders/* fits /orders/10482, but not /orders/10482/cancel. A path from the catalog, such as /orders/{order_id}, fits that operation only." value={d.paths} onChange={(paths) => set({ paths })} />
      )}
      {isWhole(d) && !there && <Preview rule={next} about={about} before={rules} others={others} added={added} changing={Boolean(rule)} />}
      <p className="text-muted-foreground">It counts after you save the rules.</p>
    </Sheet>
  );
}

function methodsFor(about: Api[]) {
  const [graphql, rest] = [about.some((a) => a.graphql), about.some((a) => !a.graphql)];
  if (graphql && rest) return [...REST, ...GRAPHQL.map((m) => ({ ...m, label: `${m.label} (GraphQL)` }))];
  return graphql ? GRAPHQL : REST;
}

const NAMED = 4;
const named = (l: Operation[]) => `${l.slice(0, NAMED).map(nameOfOperation).join(", ")}${l.length > NAMED ? ` and ${sayCount(l.length - NAMED)} more` : ""}`;

interface PreviewProps {
  rule: APIRouteRule;
  about: Api[];
  before: APIRouteRule[];
  others: APIRouteRule[];
  added: APIRouteRule[];
  changing: boolean;
}

function Preview({ rule, about, before, others, added, changing }: PreviewProps) {
  const now = [...others, ...added, rule];
  const changes = about.map((a) => differenceFor(a, before, now));
  const [opens, closes] = [changes.flatMap((c) => c.opens), changes.flatMap((c) => c.closes)];
  return (
    <div role="status" className="grid gap-1 border-l-3 border-l-primary pl-2 wrap-anywhere">
      <p>{sayFits(rule, about)}</p>
      {opens.length > 0 && <p><b>Opens {sayCount(opens.length)}:</b> {named(opens)}.</p>}
      {closes.length > 0 && <p><b>Closes {sayCount(closes.length)}:</b> {named(closes)}.</p>}
      {opens.length + closes.length === 0 && about.some((a) => a.operations.length > 0) && <p>Nothing opens or closes now.</p>}
      <SideEffect rule={rule} about={about} others={others} added={added} changing={changing} />
    </div>
  );
}

function sayFits(rule: APIRouteRule, about: Api[]): string {
  if (about.length === 0) return "It fits no connection that the persona may use.";
  const operations = about.flatMap((a) => a.operations);
  if (operations.length === 0) return "The operations are not known, so what it fits cannot be shown.";
  const fits = operations.filter((o) => covers(rule, o));
  const calls = operations.filter((o) => namesOneCall(rule, o)).slice(0, 3).map((o) => `“${nameOfOperation(o)}”`).join(", ");
  if (fits.length > 0) return `It fits ${plural(fits.length, "operation")}: ${named(fits)}.${calls && ` It also fits single calls of ${calls}.`}`;
  return calls ? `It fits single calls of ${calls}. The other calls stay as they are.` : "It fits no operation today.";
}

/** The first rule of an API closes all that it does not allow, which nobody expects of a rule that allows. */
function SideEffect({ rule, about, others, added, changing }: Omit<PreviewProps, "before">) {
  if (isDeny(rule)) {
    if (added.length > 0) return <p>{added.length === 1 ? `${added[0]!.connection} has no other rule, so a second one is added that allows the rest there.` : `${sayCount(added.length)} APIs have no other rule. For each of them a rule is added that allows the rest.`}</p>;
    return isPlain(rule.connection) ? null : <p>An API that is added later and fits is closed until a rule allows something there.</p>;
  }
  const first = about.filter((a) => rulesFor(others, a.name).length === 0);
  if (first.length === 0) return null;
  const word = changing ? "only" : "first";
  if (first.length === about.length) return <p>It is the {word} rule there, so everything that it does not allow is closed.</p>;
  return <p>For {first.slice(0, NAMED).map((a) => a.name).join(", ")}{first.length > NAMED && ` and ${sayCount(first.length - NAMED)} more`} it is the {word} rule, so there everything that it does not allow is closed.</p>;
}
