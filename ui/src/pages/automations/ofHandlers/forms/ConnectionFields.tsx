import { Database, Plug } from "lucide-react";

import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { findConnections, useConnectionsLike } from "@/api/automations/callTry";
import { RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { TextField } from "@/components/ui/text-field";
import type { PickItem, PickSource } from "@/lib/picker";
import { useDebounced } from "@/lib/useDebounced";
import { plural, sayCount } from "@/lib/values";
import { patternProblem } from "./callDraft";

// On which connection a policy, a transform or a watch works: one, or all whose
// name is like another.

const KIND: Record<ListedConnection["kind"], string> = { api: "API", graphql: "GraphQL", mcp: "MCP", trino: "Trino", s3: "S3", appdb: "Application database" };

type Found = PickItem & { connection: ListedConnection };
const itemOf = (c: ListedConnection): Found => ({ id: c.name, name: c.name, detail: [KIND[c.kind], c.description].filter(Boolean).join(". "), icon: c.kind === "trino" || c.kind === "appdb" ? Database : Plug, connection: c });

const SOURCE: PickSource = {
  word: ["connection", "connections"],
  placeholder: "Search connections",
  whenEmpty: "There are no connections yet.",
  search: async (text, signal) => {
    const { items, total } = await findConnections(text, signal);
    return { items: items.map(itemOf), total };
  },
};

export interface Where {
  mode: "one" | "like";
  /** The connection that is chosen. */
  one: string;
  /** "store-system-*" */
  like: string;
  /** One that fits, whose operations and fields can be offered. */
  known?: ListedConnection;
}

/** The name that the handler is saved with. */
export const nameOfWhere = ({ mode, one, like }: Where): string => (mode === "one" ? one : like.trim());

const FEW = 5;

function Like({ value, onChange }: { value: Where; onChange: (w: Where) => void }) {
  return <TextField label="Name, with * for any characters" required max={120} code example="store-system-*" missing="Enter a name with *, such as store-system-*." value={value.like} onChange={(like) => onChange({ ...value, like })} check={(text) => patternProblem(text.trim())} />;
}

/** The connections that fit the name now. */
export function useLike({ mode, like }: Where) {
  const asked = useDebounced(mode === "like" && !patternProblem(like.trim()) ? like.trim() : "", 300);
  return useConnectionsLike(asked).data;
}

function Fits({ fit, all }: { fit: ListedConnection[]; all: boolean }) {
  if (fit.length === 0) return <Note tone="warn" title="No connection has a name like this now.">It does nothing until there is one.</Note>;
  const names = fit.slice(0, FEW).map((c) => c.name).join(", ");
  const more = fit.length - FEW;
  return <p className="text-xs text-muted-foreground wrap-anywhere">Fits {all ? "" : "at least "}{plural(fit.length, "connection")} now: {names}{more > 0 && ` and ${sayCount(more)} more`}.</p>;
}

export function ConnectionFields({ value, onChange }: { value: Where; onChange: (w: Where) => void }) {
  const like = useLike(value);
  return (
    <>
      <RadioField
        label="Connection"
        value={value.mode}
        onChange={(mode) => onChange({ ...value, mode })}
        options={[{ value: "one", label: "One connection" }, { value: "like", label: "All connections with a name like", help: "Also those that are added later." }]}
        under={{
          one: <PickOneField label="Which connection" required missing="Select a connection." source={SOURCE} known={value.one ? [{ id: value.one, name: value.one }] : []} value={value.one || null} onChange={(name, item) => onChange({ ...value, one: name ?? "", known: (item as Found | null)?.connection })} />,
          like: <Like value={value} onChange={onChange} />,
        }}
      />
      {value.mode === "like" && like && <Fits {...like} />}
    </>
  );
}
