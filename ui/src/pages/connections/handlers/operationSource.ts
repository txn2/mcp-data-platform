import { useState } from "react";
import { Eye, FileCode, Pencil } from "lucide-react";

import { useTools } from "@/api/admin/hooks";
import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { ofAdminConnection, useOperations, useOperationsOf, type Operation, type OperationDetail, type Schema, type Shapes } from "@/api/apis/operations";
import type { PickItem, PickSource } from "@/lib/picker";
import { fieldsOf, kindOf, shapeOf } from "@/pages/apis/operations/shape";

// The operations of a connection, and the fields that they have, to choose from (#3463).

const PATTERN = /^[\w*.\-{}]+$/;
const BY_PATH = /^(\*|GET|POST|PUT|PATCH|DELETE|HEAD) (\*|\/\S*)$/i;

/** A name with *, or a method and a path. */
export const isPattern = (text: string): boolean => text.length < 200 && (PATTERN.test(text) || BY_PATH.test(text));

const typed = (text: string): PickItem | null => {
  const id = text.trim();
  return isPattern(id) ? { id, name: id, detail: id.includes("*") ? "Matches all names of this pattern" : "Entered", icon: FileCode, fresh: "Entered" } : null;
};

const itemOf = (o: Operation): PickItem => ({ id: o.id, name: o.id, detail: [o.summary, `${o.method} ${o.path}`].filter(Boolean).join(". "), group: o.reads ? "Read-only" : "Change data", icon: o.reads ? Eye : Pencil });

const isListed = (c: ListedConnection) => c.kind === "api";

/** The tools that a connection of another kind is called with. */
function useToolNames(connection: ListedConnection) {
  const read = useTools();
  const own = read.data?.tools.filter((t) => t.kind === connection.kind && (connection.kind !== "mcp" || t.connection === connection.name)).map((t) => t.name);
  return { ...read, names: own && [...new Set(own)] };
}

export function useOperationSource(connection: ListedConnection): PickSource {
  const [q, setQ] = useState("");
  const api = isListed(connection);
  const ops = useOperations(ofAdminConnection(connection.kind, connection.name), { q, does: "" }, api);
  const tools = useToolNames(connection);
  const read = api ? ops : tools;
  const items = api ? ops.data?.items.map(itemOf) : tools.names?.map((name): PickItem => ({ id: name, name, icon: FileCode }));
  return {
    word: ["operation", "operations"],
    placeholder: "Search operations, or enter a pattern",
    items: items ?? [],
    total: api ? ops.data?.total : undefined,
    onSearch: api ? setQ : undefined,
    loading: read.isPending,
    failed: read.isError,
    onRetry: () => void read.refetch(),
    accept: typed,
    hint: api ? "You can also enter a pattern: POST * matches all POST calls, and list* matches all names that start with “list”." : "You can also enter a pattern: trino_* matches all names that start with “trino_”.",
    whenEmpty: "The operations of this connection are unknown. Enter a name or a pattern.",
  };
}

export interface CallField {
  /** Where it is, and its name: "body.customer.id". */
  id: string;
  name: string;
  kind: string;
  choices?: string[];
}

const DEEP = 3;

/** The fields of a shape, those in groups with the way to them. Lists are not opened. */
function inside(schema: Schema | undefined, shapes: Shapes, under: string, level = 0): CallField[] {
  return fieldsOf(schema, shapes).filter((f) => f.name !== "any name").flatMap((f): CallField[] => {
    const id = `${under}.${f.name}`;
    const kind = kindOf(f.schema, shapes);
    if (kind === "Group" && level < DEEP) return inside(f.schema, shapes, id, level + 1);
    return [{ id, name: id.slice(id.indexOf(".") + 1), kind, choices: shapeOf(f.schema, shapes).schema.enum?.map(String) }];
  });
}

const sentBy = (op: OperationDetail): CallField[] => [
  ...op.parameters.filter((p) => p.in === "path" || p.in === "query").map((p): CallField => ({ id: `${p.in}.${p.name}`, name: p.name, kind: kindOf(p.schema, op.shapes), choices: shapeOf(p.schema, op.shapes).schema.enum?.map(String) })),
  ...inside(op.body?.schema, op.shapes, "body"),
];

const answeredBy = (op: OperationDetail): CallField[] => inside(op.responses.find((r) => r.status.startsWith("2"))?.schema, op.shapes, "body");

const unique = (fields: CallField[]) => [...new Map(fields.map((f) => [f.id, f])).values()];

const READ_AT_ONCE = 8;

/** What the chosen operations send and answer. Empty where the portal has no description of them. */
export function useCallFields(connection: ListedConnection, operations: string[]) {
  const named = isListed(connection) ? operations.filter((o) => PATTERN.test(o) && !o.includes("*")).slice(0, READ_AT_ONCE) : [];
  const read = useOperationsOf(ofAdminConnection(connection.kind, connection.name), named.map((id) => ({ id, spec: "" })));
  return { sent: unique(read.flatMap(sentBy)), answered: unique(read.flatMap(answeredBy)) };
}
