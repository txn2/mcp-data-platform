import { Archive, Database, Plug, Server, type LucideIcon } from "lucide-react";

import type { ConnectionKind, ConnectionState, ListedConnection } from "@/api/admin/hooks/connectionList";
import type { Tone } from "@/lib/status";
import { sayWhen } from "@/lib/values";

// What the pages of the connections call things (#3461).

export const KINDS: Record<ConnectionKind, { label: string; help: string; icon: LucideIcon }> = {
  trino: { label: "Trino", help: "Tables of a query engine", icon: Database },
  s3: { label: "S3", help: "Files in buckets", icon: Archive },
  mcp: { label: "MCP", help: "Tools of another server", icon: Server },
  api: { label: "API", help: "A web API", icon: Plug },
  graphql: { label: "GraphQL", help: "A web API that is asked with queries", icon: Plug },
  appdb: { label: "Application database", help: "The PostgreSQL database of an application", icon: Database },
};

export const isKind = (kind: string): kind is ConnectionKind => Object.keys(KINDS).includes(kind);
export const kindLabel = (kind: string): string => (isKind(kind) ? KINDS[kind].label : kind);

export const STATES: Record<ConnectionState, { word: string; tone: Tone }> = {
  waiting: { word: "Waiting for a value", tone: "bad" },
  down: { word: "Does not answer", tone: "bad" },
  refused: { word: "Refused the key or password", tone: "bad" },
  sign_in: { word: "Sign in again", tone: "bad" },
  not_renewed: { word: "Sign-in was not renewed", tone: "warn" },
  no_schema: { word: "No schema", tone: "bad" },
  trouble: { word: "Needs attention", tone: "warn" },
  no_description: { word: "No API description", tone: "warn" },
  sign_in_unknown: { word: "Sign-in not known", tone: "wait" },
  unknown: { word: "Not known", tone: "wait" },
  works: { word: "Works", tone: "ok" },
};

/** How serious its state is. A database can have a number past a limit, or be in danger. */
export const toneOf = (c: ListedConnection): Tone => (c.state === "trouble" && reasonOf(c) === "critical" ? "bad" : STATES[c.state].tone);

const isState = (state: string): state is ConnectionState => Object.keys(STATES).includes(state);
export const stateWord = (state: string): string => (isState(state) ? STATES[state].word : state);

/** The words the server has of its own for why something failed. Anything else is what the other system said. */
const REASONS: Record<string, string> = {
  never: "Nobody signed in yet",
  http_401: "It answered 401 Unauthorized",
  http_403: "It answered 403 Forbidden",
  http_502: "It answered 502 Bad Gateway",
  http_503: "It answered 503 Service Unavailable",
  http_504: "It answered 504 Gateway Timeout",
  temporarily_unavailable: "The sign-in service had a problem for a moment",
  timeout: "It did not answer in time",
  network_error: "The network connection failed",
  transport_error: "The network connection failed",
  credential_refused: "It did not accept the key or password",
  invalid_grant: "The service ended the sign-in",
  no_refresh_token: "The service gave the portal nothing to renew it with",
  refresh_expired: "The longest time for the sign-in is over",
  warning: "Its health check found a number past a limit",
  critical: "Its health check found something urgent",
  max_lifetime: "The longest time for the sign-in is over",
};

export const sayReason = (reason?: string): string => (reason ? (REASONS[reason] ?? reason) : "");

export const PAGE = "/admin/connections";
/** The page of a connection, or one of its parts. */
export const pageOf = ({ kind, name }: Pick<ListedConnection, "kind" | "name">, part?: string): string => `${PAGE}/${kind}/${encodeURIComponent(name)}${part ? `/${part}` : ""}`;

const lastAnswer = (c: ListedConnection) => (c.last_answer_at ? `Last answer ${sayWhen(new Date(c.last_answer_at))}` : "");

const secrets = (names: string[]) => (names.length === 1 ? `The secret “${names[0]}” has no value yet` : `The secrets ${names.map((n) => `“${n}”`).join(", ")} have no value yet`);

const reasonOf = (c: ListedConnection) => c.problems[0]?.reason;

const WHY: Partial<Record<ConnectionState, (c: ListedConnection) => string>> = {
  works: lastAnswer,
  unknown: (c) => lastAnswer(c) || "No call and no test was answered yet",
  waiting: (c) => (c.waiting_for?.length ? secrets(c.waiting_for) : ""),
  no_description: () => "People and assistants cannot find out what it does",
  sign_in_unknown: () => "The state of the sign-in did not load",
  sign_in: (c) => (reasonOf(c) === "never" ? "" : sayReason(reasonOf(c))),
};

/** Why it stands as it does, in one sentence. */
export const whyOf = (c: ListedConnection): string => WHY[c.state]?.(c) ?? sayReason(reasonOf(c));

/** The state as the page says it: nobody can sign in "again" who never did. */
const wordFor = (state: ConnectionState, reason?: string): string => (state === "sign_in" && reason === "never" ? "Not signed in yet" : STATES[state].word);
export const wordOf = (c: ListedConnection): string => wordFor(c.state, reasonOf(c));

/** What else is wrong with it: "no API description, sign in again". */
export const alsoOf = (c: ListedConnection): string => c.problems.slice(1).map((p) => wordFor(p.state, p.reason).replace(/^[A-Z](?=[a-z])/, (letter) => letter.toLowerCase())).join(", ");

export const SET_IN = {
  file: { label: "The configuration file", help: "It cannot be changed here" },
  portal: { label: "The portal", help: "Someone added it here" },
  system: { label: "By the portal itself", help: "It belongs to the portal" },
} as const;
