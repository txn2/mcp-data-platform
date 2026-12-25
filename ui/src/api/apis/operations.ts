import { keepPreviousData, useInfiniteQuery, useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetchAt } from "@/api/admin/client";

// The operations of a service, of an API catalog and of the portal itself
// (#3424, #3425, #3460). The three are read in the same shape, so one list and
// one page show them.

export type Does = "" | "read" | "change";

/** Whom an operation of the portal is for. */
export type For = "everyone" | "link" | "administrators";

export interface Operation {
  id: string;
  /** The part of the description it is in. */
  spec: string;
  method: string;
  path: string;
  summary: string;
  topics: string[];
  reads: boolean;
  deprecated: boolean;
  /** Only for the portal's own operations. */
  for?: For;
  try?: "here" | "apis" | "no";
  callback?: boolean;
}

export interface OperationGroup {
  /** What the filter takes. */
  value: string;
  topic: string;
  /** The part it is in, or whom it is for. */
  under: string;
  count: number;
}

export interface OperationPage {
  items: Operation[];
  total: number;
  all: number;
  reads: number;
  changes: number;
  groups: OperationGroup[];
  /** There are operations that this person may not use. */
  moreNotAllowed: boolean;
  unread: { name: string; reason?: string }[];
  /** The service, when the operations are those of one. */
  service?: { name: string; listed: boolean; description?: string; url?: string };
}

/** JSON schema. A reference names one of the shapes beside it. */
export interface Schema {
  $ref?: string;
  type?: string | string[];
  format?: string;
  title?: string;
  description?: string;
  enum?: unknown[];
  default?: unknown;
  example?: unknown;
  required?: string[];
  properties?: Record<string, Schema>;
  items?: Schema;
  additionalProperties?: Schema;
  oneOf?: Schema[];
  anyOf?: Schema[];
  allOf?: Schema[];
}

export type Shapes = Record<string, Schema>;

export interface Parameter {
  name: string;
  in: "path" | "query" | "header" | "cookie" | "argument" | "form";
  required?: boolean;
  description?: string;
  schema?: Schema;
}

export interface OperationBody {
  as: "json" | "form" | "text" | "file";
  required?: boolean;
  description?: string;
  content_types?: string[];
  schema?: Schema;
}

export interface OperationAnswer {
  status: string;
  description?: string;
  content_types?: string[];
  schema?: Schema;
}

/** What a call sends. */
export interface Values {
  path_params?: Record<string, unknown>;
  query_params?: Record<string, unknown>;
  headers?: Record<string, unknown>;
  body?: unknown;
  /** Of a GraphQL operation. */
  variables?: Record<string, unknown>;
}

export interface SavedCall {
  name: string;
  description?: string;
  created_by?: string;
  /** Missing when the platform did not keep them. */
  values?: Values;
}

export interface OperationDetail extends Operation {
  kind: "rest" | "soap" | "graphql";
  description: string;
  parameters: Parameter[];
  body?: OperationBody;
  responses: OperationAnswer[];
  shapes: Shapes;
  /** What to copy of a GraphQL operation. */
  document?: string;
  variables?: string;
  saved: SavedCall[];
}

/** Where operations come from, and how its routes are written. */
export interface OperationSource {
  /** What it is kept under. */
  key: readonly string[];
  base: string;
  list: string;
  one: string;
  /** The end of the address of one operation. */
  oneEnd: string;
  topics?: string;
  read: (answer: never) => OperationPage;
  readOne: (answer: never) => OperationDetail;
}

interface ServerOperation {
  operation_id: string;
  spec?: string;
  method: string;
  path: string;
  summary?: string;
  topics?: string[];
  reads: boolean;
  deprecated?: boolean;
}

interface ServerPage {
  connection?: OperationPage["service"];
  items: ServerOperation[] | null;
  total: number;
  all: number;
  reads: number;
  changes: number;
  groups?: { value: string; spec: string; topic: string; count: number }[] | null;
  more_not_allowed?: boolean;
  unread?: OperationPage["unread"] | null;
}

type ServerDetail = ServerOperation & Pick<OperationDetail, "kind" | "body" | "document" | "variables"> & {
  description?: string;
  parameters?: Parameter[] | null;
  responses?: OperationAnswer[] | null;
  shapes?: Shapes | null;
  saved?: SavedCall[] | null;
};

const operationOf = ({ operation_id, spec = "", summary = "", topics, deprecated = false, method, path, reads }: ServerOperation): Operation =>
  ({ id: operation_id, spec, method, path, summary, topics: topics ?? [], reads, deprecated });

function pageOf({ items, groups, unread, more_not_allowed, connection, total, all, reads, changes }: ServerPage): OperationPage {
  return {
    items: (items ?? []).map(operationOf),
    groups: (groups ?? []).map(({ spec, ...g }) => ({ ...g, under: spec })),
    total, all, reads, changes,
    moreNotAllowed: Boolean(more_not_allowed),
    unread: unread ?? [],
    service: connection,
  };
}

/** The lists of an operation, which the server leaves out when they are empty. */
const listsOf = (d: Pick<ServerDetail, "parameters" | "responses" | "shapes" | "saved">) =>
  ({ parameters: d.parameters ?? [], responses: d.responses ?? [], shapes: d.shapes ?? {}, saved: d.saved ?? [] });

const detailOf = (d: ServerDetail): OperationDetail => ({ ...operationOf(d), ...listsOf(d), kind: d.kind, description: d.description ?? "", body: d.body, document: d.document, variables: d.variables });

interface ReferenceOperation {
  name: string;
  method: string;
  path: string;
  summary: string;
  topic: string;
  for: For;
  reads: boolean;
  try: Operation["try"];
  callback?: boolean;
}

type ReferencePage = Pick<ServerPage, "total" | "all" | "reads" | "changes"> & {
  operations: ReferenceOperation[] | null;
  groups?: { value: string; for: For; topic: string; count: number }[] | null;
};

const referenceOf = ({ name, topic, ...o }: ReferenceOperation): Operation =>
  ({ id: name, spec: "", method: o.method, path: o.path, summary: o.summary, topics: topic ? [topic] : [], reads: o.reads, deprecated: false, for: o.for, try: o.try, callback: o.callback });

const referencePageOf = ({ operations, groups, total, all, reads, changes }: ReferencePage): OperationPage => ({
  items: (operations ?? []).map(referenceOf),
  groups: (groups ?? []).map(({ for: under, ...g }) => ({ ...g, under })),
  total, all, reads, changes, moreNotAllowed: false, unread: [],
});

const referenceDetailOf = (d: ReferenceOperation & ServerDetail): OperationDetail => ({ ...referenceOf(d), ...listsOf(d), kind: "rest", description: d.description ?? "", body: d.body, saved: [] });

const enc = encodeURIComponent;

export const ofConnection = (name: string): OperationSource =>
  ({ key: ["api-browse", name], base: `/api/v1/apis/${enc(name)}`, list: "/operation-list", one: "/operations/", oneEnd: "/detail", topics: "/topics", read: pageOf, readOne: detailOf });

/** Every operation of a connection, for an administrator, whatever a persona may use. */
export const ofAdminConnection = (kind: string, name: string): OperationSource =>
  ({ key: ["connections", kind, name, "operations"], base: `/api/v1/admin/connections/${enc(kind)}/${enc(name)}`, list: "/operations/list", one: "/operations/", oneEnd: "/detail", topics: "/operations/topics", read: pageOf, readOne: detailOf });

export const ofCatalog = (id: string): OperationSource =>
  ({ key: ["api-catalogs", id, "operations"], base: `/api/v1/admin/api-catalogs/${enc(id)}`, list: "/operations/list", one: "/operations/", oneEnd: "/detail", topics: "/operations/topics", read: pageOf, readOne: detailOf });

export const ofPortal: OperationSource =
  { key: ["api-reference"], base: "/api/v1/portal/api-reference", list: "/list", one: "/operations/", oneEnd: "", read: referencePageOf, readOne: referenceDetailOf };

/** What the list is narrowed to. */
export interface Look {
  q: string;
  does: Does;
}

/** The most the server answers at once. A list that is no longer comes whole. */
export const WHOLE = 200;
const STEP = 50;

/** An address that was pasted finds its operation by its path. What stands behind it would find nothing. */
const plainAddress = (words: string) => (/^(https?:\/)?\/\S+$/.test(words) ? words.replace(/[?#].*$/, "") : words);

function question({ q, does }: Look, perPage: number, group?: string, page = 1) {
  const asked = new URLSearchParams();
  const words = plainAddress(q.trim());
  if (words) asked.set("q", words.slice(0, WHOLE));
  if (does) asked.set("f.do", does);
  if (group !== undefined) asked.set("f.group", group);
  if (page > 1) asked.set("page", `${page}`);
  asked.set("per_page", `${perPage}`);
  return `?${asked}`;
}

const ask = async ({ base, list, read }: OperationSource, query: string) => read(await apiFetchAt<never>(base, `${list}${query}`));

export function useOperations(source: OperationSource, look: Look, enabled = true) {
  const query = question(look, WHOLE);
  return useQuery({
    queryKey: [...source.key, "list", query],
    queryFn: () => ask(source, query),
    // The list from before stays while the next one is on its way, but never that of another service.
    placeholderData: (before, last) => (last && source.key.every((k, i) => last.queryKey[i] === k) ? keepPreviousData(before) : undefined),
    enabled,
  });
}

/** One topic of a list that is too long to come whole. */
export function useGroupOperations(source: OperationSource, look: Look, group: string, enabled: boolean) {
  return useInfiniteQuery({
    queryKey: [...source.key, "group", group, look.q, look.does],
    queryFn: ({ pageParam }) => ask(source, question(look, STEP, group, pageParam)),
    initialPageParam: 1,
    getNextPageParam: (last, pages) => (pages.length * STEP < last.total ? pages.length + 1 : undefined),
    enabled,
  });
}

export interface Topic {
  name: string;
  count: number;
  operations: Operation[];
}

export function useTopics(source: OperationSource, enabled: boolean) {
  return useQuery({
    queryKey: [...source.key, "topics"],
    queryFn: async (): Promise<Topic[]> => {
      const { topics } = await apiFetchAt<{ topics: { name: string; count: number; operations: ServerOperation[] | null }[] | null }>(source.base, source.topics!);
      return (topics ?? []).map((t) => ({ ...t, operations: (t.operations ?? []).map(operationOf) }));
    },
    enabled: enabled && source.topics !== undefined,
  });
}

/** An operation of a source: its name, and the part it is in. */
export interface OperationRef {
  id: string;
  spec: string;
}

const inPart = (spec: string) => (spec ? `?spec=${enc(spec)}` : "");

const oneOf = (source: OperationSource, op: OperationRef | null) => ({
  queryKey: [...source.key, "one", op?.spec, op?.id],
  queryFn: async () => source.readOne(await apiFetchAt<never>(source.base, `${source.one}${enc(op!.id)}${source.oneEnd}${inPart(op!.spec)}`)),
  enabled: op !== null,
});

export const useOperation = (source: OperationSource, op: OperationRef | null) => useQuery(oneOf(source, op));

/** Several operations at once: those that have been read by now. */
export const useOperationsOf = (source: OperationSource, ops: OperationRef[]): OperationDetail[] =>
  useQueries({ queries: ops.map((op) => oneOf(source, op)) }).flatMap((read) => read.data ?? []);

/** Reads a shape that the first answer had no room for, and puts it with the others. */
export function useMissingShape(source: OperationSource, op: OperationRef) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (shape: string) => apiFetchAt<{ shapes: Shapes }>(source.base, `${source.one}${enc(op.id)}/shapes/${enc(shape)}${inPart(op.spec)}`),
    // An address may name the operation without its part, so each answer about it is looked at.
    onSuccess: ({ shapes }) => qc.setQueriesData<OperationDetail>({ queryKey: [...source.key, "one"] }, (now) => (now?.id === op.id && now.spec === op.spec ? { ...now, shapes: { ...now.shapes, ...shapes } } : now)),
  });
}

/** How a call from the portal ended. */
export interface CallAnswer {
  outcome: "answered" | "failed" | "refused" | "held";
  status?: number;
  message?: string;
  hint?: string;
  took_ms: number;
  body?: unknown;
  /** The answer was longer than is shown. */
  cut?: boolean;
  bytes?: number;
  /** What kind of file it is, when it is one. */
  file?: string;
  /** Values in it that sign something in were left out. */
  hidden?: boolean;
  approval_id?: string;
}

/** Sends a real call through a connection, with the person's own rights. */
export const callThrough = (connection: string, op: OperationRef, values: Values) =>
  apiFetchAt<CallAnswer>(ofConnection(connection).base, `/operations/${enc(op.id)}/try${inPart(op.spec)}`, { method: "POST", body: JSON.stringify(values) });
