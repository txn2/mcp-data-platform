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
    if (!isPlain(text)) return "Pattern";
    return off.includes(text) ? "The persona cannot use this connection" : "No connection has this name";
  };
  return {
    word: ["connection", "connections"],
    placeholder: "Choose a connection or enter a pattern such as shop*",
    items: apis.map((a) => ({ id: a.name, name: a.name, detail: a.operations.length ? plural(a.operations.length, "operation") : "The list of operations is not available", icon: Plug })),
    accept: (text) => (wrongName(text.trim()) ? null : { id: text.trim(), name: text.trim(), detail: detail(text.trim()), icon: Plug }),
    hint: "A name cannot contain spaces or commas.",
    oneWord: true,
  };
}

function pathSource(apis: Api[]): PickSource {
  const paths = [...new Set(apis.flatMap((a) => a.operations.map((o) => o.path)))];
  return {
    word: ["path", "paths"],
    placeholder: "Choose a path or enter one such as /orders/*",
    items: paths.map((p) => ({ id: p, name: p, icon: Route })),
    accept: (text) => (wrongPath(text.trim()) ? null : { id: text.trim(), name: text.trim(), icon: Route }),
    hint: "A path starts with a slash, such as /orders/*. It cannot contain spaces or commas.",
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
      title={rule ? "Edit rule" : "Add rule"}
      onClose={onClose}
      dirty={d !== start}
      onSubmit={() => { if (!there) onRules([...others, ...added, next]); }}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">{rule ? "Apply" : "Add"}</Button></>}
    >
      <PickOneField label="Connection" required missing="Choose a connection." source={connectionSource(apis, off)} value={d.connection} onChange={(id) => set({ connection: id })} error={there ? "This rule already exists." : ""} />
      <RadioField label="Action" value={d.action} onChange={(action) => set({ action })} options={[{ value: "allow", label: "Allow" }, { value: "deny", label: "Deny", help: "Deny overrides all rules that allow." }]} />
      <SegmentField label="Operations" value={d.what} onChange={(what) => set({ what })} options={[{ value: "all", label: "All" }, { value: "read", label: "Read-only" }, { value: "some", label: "Selected methods" }]} />
      {d.what === "some" && <ChecksField label="Methods" required value={d.methods} onChange={(methods) => set({ methods })} options={methodsFor(about)} />}
      <SegmentField label="Paths" value={d.where} onChange={(where) => set({ where })} options={[{ value: "all", label: "All paths" }, { value: "some", label: "Selected paths" }]} />
      {d.where === "some" && (
        <PickManyField label="Selected paths" required missing="Choose or enter a path." max={50} source={pathSource(about)} help="Use * for one part of a path: /orders/* matches /orders/10482 but not /orders/10482/cancel. A path from the catalog, such as /orders/{order_id}, matches only that operation." value={d.paths} onChange={(paths) => set({ paths })} />
      )}
      {isWhole(d) && !there && <Preview rule={next} about={about} before={rules} others={others} added={added} changing={Boolean(rule)} />}
      <p className="text-muted-foreground">Applies after you save the rules.</p>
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
      {opens.length > 0 && <p><b>Allows {sayCount(opens.length)}:</b> {named(opens)}.</p>}
      {closes.length > 0 && <p><b>Blocks {sayCount(closes.length)}:</b> {named(closes)}.</p>}
      {opens.length + closes.length === 0 && about.some((a) => a.operations.length > 0) && <p>No operations change now.</p>}
      <SideEffect rule={rule} about={about} others={others} added={added} changing={changing} />
    </div>
  );
}

function sayFits(rule: APIRouteRule, about: Api[]): string {
  if (about.length === 0) return "No connection that the persona can use matches.";
  const operations = about.flatMap((a) => a.operations);
  if (operations.length === 0) return "The matching operations cannot be shown, because the list of operations is not available.";
  const fits = operations.filter((o) => covers(rule, o));
  const calls = operations.filter((o) => namesOneCall(rule, o)).slice(0, 3).map((o) => `“${nameOfOperation(o)}”`).join(", ");
  if (fits.length > 0) return `Matches ${plural(fits.length, "operation")}: ${named(fits)}.${calls && ` It also matches some calls of ${calls}.`}`;
  return calls ? `Matches some calls of ${calls}. Other calls are not affected.` : "Matches no operation now.";
}

/** The first rule of an API closes all that it does not allow, which nobody expects of a rule that allows. */
function SideEffect({ rule, about, others, added, changing }: Omit<PreviewProps, "before">) {
  if (isDeny(rule)) {
    if (added.length > 0) return <p>{added.length === 1 ? `${added[0]!.connection} has no other rule, so a second rule that allows all other operations is added.` : `${sayCount(added.length)} APIs have no other rule. A rule that allows all other operations is added for each of them.`}</p>;
    return isPlain(rule.connection) ? null : <p>If a matching API is added later, it is blocked until a rule allows its operations.</p>;
  }
  const first = about.filter((a) => rulesFor(others, a.name).length === 0);
  if (first.length === 0) return null;
  const word = changing ? "only" : "first";
  if (first.length === about.length) return <p>This is the {word} rule for this API. Operations that no rule allows are blocked.</p>;
  return <p>Type {first.slice(0, NAMED).map((a) => a.name).join(", ")}{first.length > NAMED && ` and ${sayCount(first.length - NAMED)} more`} this is the {word} rule. Operations that no rule allows are blocked there.</p>;
}
