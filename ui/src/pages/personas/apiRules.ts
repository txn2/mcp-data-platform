import type { APIRouteConnection, APIRouteOperation, APIRouteRule } from "@/api/admin/types";
import { isPlain } from "@/lib/rule";
import { matcher, readPattern } from "@/lib/rulePattern";
import { plural, sayCount } from "@/lib/values";
import type { Changed } from "./SaveBar";

// Which operations of an API a persona may call (#3482), decided as the server
// does: a connection that no rule names is open, a rule that denies wins, and
// otherwise one has to allow it. The order of the rules decides nothing.

export type Operation = APIRouteOperation;

/** An API or GraphQL connection that the persona may use, with what it offers. */
export interface Api {
  name: string;
  graphql: boolean;
  operations: Operation[];
}

export const apiOf = (c: APIRouteConnection): Api => ({ name: c.name, graphql: c.kind === "graphql", operations: c.operations });

export const nameOfOperation = (o: Operation) => o.summary || o.path;
export const isDeny = (r: APIRouteRule) => r.action === "deny";
const listOf = (all: string[] | undefined) => all ?? [];

export const ruleKey = (r: APIRouteRule) => [isDeny(r) ? "deny" : "allow", r.connection, listOf(r.methods).join(","), listOf(r.paths).join(",")].join(" ");
export const sameApiRules = (a: APIRouteRule[], b: APIRouteRule[]) => a.length === b.length && a.every((r) => b.some((x) => ruleKey(x) === ruleKey(r))) && b.every((r) => a.some((x) => ruleKey(x) === ruleKey(r)));

const fits = (patterns: string[] | undefined, value: string) => listOf(patterns).length === 0 || listOf(patterns).some((p) => p === value || matcher(p)(value));
export const isFor = (r: APIRouteRule, api: string) => matcher(r.connection)(api);
export const covers = (r: APIRouteRule, o: Operation) => fits(r.methods, o.method) && fits(r.paths, o.path);
export const rulesFor = (rules: APIRouteRule[], api: string) => rules.filter((r) => isFor(r, api));

/** It names single calls of an operation, such as /orders/10482, and not all of it. */
export function namesOneCall(r: APIRouteRule, o: Operation): boolean {
  if (!fits(r.methods, o.method) || listOf(r.paths).length === 0 || fits(r.paths, o.path)) return false;
  const template = o.path.split("/");
  return listOf(r.paths).some((p) => {
    const parts = p.split("/");
    return parts.length === template.length && !p.includes("{") && parts.every((part, i) => (template[i]!.includes("{") ? part !== "" : matcher(part)(template[i]!)));
  });
}

export interface RouteDecision {
  /** open: no rule names the connection. none: rules name it, and none allows this. */
  kind: "open" | "allow" | "deny" | "none";
  by?: APIRouteRule;
}

export function decideRoute(rules: APIRouteRule[], api: string, o: Operation): RouteDecision {
  const own = rulesFor(rules, api);
  if (own.length === 0) return { kind: "open" };
  const deny = own.find((r) => isDeny(r) && covers(r, o));
  if (deny) return { kind: "deny", by: deny };
  const allow = own.find((r) => !isDeny(r) && covers(r, o));
  return allow ? { kind: "allow", by: allow } : { kind: "none" };
}

export const isOpen = (rules: APIRouteRule[], api: string, o: Operation) => ["open", "allow"].includes(decideRoute(rules, api, o).kind);

/* ---------- one operation ---------- */

/** It is about exactly this operation. */
export const isOwn = (r: APIRouteRule, api: string, o: Operation) =>
  r.connection === api && listOf(r.methods).length === 1 && r.methods![0] === o.method && listOf(r.paths).length === 1 && r.paths![0] === o.path;

export type Own = "allow" | "deny" | "";
export function ownOf(rules: APIRouteRule[], api: string, o: Operation): Own {
  const own = rules.filter((r) => isOwn(r, api, o));
  if (own.length === 0) return "";
  return own.some(isDeny) ? "deny" : "allow";
}

const everything = (connection: string): APIRouteRule => ({ connection, action: "allow" });
/** One that denies would close the whole API where nothing else allows anything. The rest is then allowed beside it. */
export const besides = (rules: APIRouteRule[], rule: APIRouteRule, apis: Api[]): APIRouteRule[] =>
  isDeny(rule) ? apis.filter((a) => isFor(rule, a.name) && rulesFor(rules, a.name).length === 0).map((a) => everything(a.name)) : [];

/** The rules after one operation was allowed, denied, or left to the other rules. */
export function withOperation(rules: APIRouteRule[], api: Api, o: Operation, own: Own): APIRouteRule[] {
  const rest = rules.filter((r) => !isOwn(r, api.name, o));
  if (!own) return rest;
  const rule: APIRouteRule = { connection: api.name, methods: [o.method], paths: [o.path], action: own };
  return [...rest, ...besides(rest, rule, [api]), rule];
}

/* ---------- a whole connection ---------- */

const READS = { rest: ["GET", "HEAD"], graphql: ["QUERY"] };
export const readingMethods = (apis: Api[]) => [...new Set(apis.flatMap((a) => (a.graphql ? READS.graphql : READS.rest)))];
const onlyReading = (api: Api): APIRouteRule => ({ connection: api.name, methods: readingMethods([api]), action: "allow" });

/** all: nothing is ruled. read: only reading is allowed. rules: anything else. */
export type Mode = "all" | "read" | "rules";
export function modeOf(rules: APIRouteRule[], api: Api): Mode {
  const own = rulesFor(rules, api.name);
  if (own.length === 0) return "all";
  return own.length === 1 && ruleKey(own[0]!) === ruleKey(onlyReading(api)) ? "read" : "rules";
}

export const withMode = (rules: APIRouteRule[], api: Api, mode: "all" | "read") => [...rules.filter((r) => r.connection !== api.name), ...(mode === "read" ? [onlyReading(api)] : [])];
/** A rule for several connections reaches this one too, so it cannot be replaced from here. */
export const widerRule = (rules: APIRouteRule[], api: Api) => rulesFor(rules, api.name).find((r) => r.connection !== api.name);
/** Nothing there is allowed: its only rules deny. */
export const isShut = (rules: APIRouteRule[], api: Api) => {
  const own = rulesFor(rules, api.name);
  return own.length > 0 && own.every(isDeny);
};
export const allowRest = (rules: APIRouteRule[], apis: Api[]) => [...rules, ...apis.map((a) => everything(a.name))];

/* ---------- in words ---------- */

const METHODS: Record<string, string> = { QUERY: "queries", MUTATION: "changes" };

/** "Allow GET, HEAD on /orders/* and 2 more" */
export function sayRule(r: APIRouteRule): string {
  const [methods, paths] = [listOf(r.methods), listOf(r.paths)];
  const what = methods.map((m) => METHODS[m] ?? m).join(", ") || (paths.length ? "every method" : "everything");
  const more = paths.length > 3 ? ` and ${sayCount(paths.length - 3)} more` : "";
  return `${isDeny(r) ? "Deny" : "Allow"} ${what}${paths.length ? ` on ${paths.slice(0, 3).join(", ")}${more}` : ""}`;
}

/** What a rule does today: "3 operations on 2 connections". */
export function sayReach(r: APIRouteRule, apis: Api[], off: string[]): string {
  const about = apis.filter((a) => isFor(r, a.name));
  if (about.length === 0) {
    if (off.some((name) => isFor(r, name))) return "The persona cannot use this connection, so the rule has no effect";
    return isPlain(r.connection) ? "No connection has this name" : "Matches no connection now";
  }
  const operations = about.flatMap((a) => a.operations);
  if (operations.length === 0) return "The list of operations is not available";
  const n = operations.filter((o) => covers(r, o)).length;
  if (n > 0) return `${plural(n, "operation")}${about.length > 1 ? ` on ${plural(about.length, "connection")}` : ""}`;
  const calls = operations.filter((o) => namesOneCall(r, o));
  return calls.length > 0 ? `Matches some calls of ${calls.slice(0, 2).map((o) => `“${nameOfOperation(o)}”`).join(" and ")}` : "Matches no operation now";
}

export interface Opened {
  opens: Operation[];
  closes: Operation[];
}
export const differenceFor = (api: Api, was: APIRouteRule[], now: APIRouteRule[]): Opened => ({
  opens: api.operations.filter((o) => !isOpen(was, api.name, o) && isOpen(now, api.name, o)),
  closes: api.operations.filter((o) => isOpen(was, api.name, o) && !isOpen(now, api.name, o)),
});

/** What a save opens and closes, by connection. */
export const routeChanges = (apis: Api[], was: APIRouteRule[], now: APIRouteRule[]): Changed[] =>
  apis.flatMap((api) => {
    const { opens, closes } = differenceFor(api, was, now);
    return [[opens, "allowed"] as const, [closes, "blocked"] as const].filter(([l]) => l.length > 0).map(([l, word]) => ({ id: `${api.name} ${word}`, text: `${api.name}: ${plural(l.length, "operation")} ${word}`, names: l.map(nameOfOperation) }));
  });

/** Why this cannot be a path, or "". */
export function wrongPath(path: string): string {
  if (/[\s,]/.test(path)) return "A path cannot contain spaces or commas. Add one path at a time.";
  if (!path.startsWith("/")) return "A path must start with a slash, such as /orders.";
  return readPattern(path).wrong ?? "";
}
