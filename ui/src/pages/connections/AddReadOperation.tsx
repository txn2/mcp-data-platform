import { useState } from "react";
import { List } from "lucide-react";

import type { CalledPaths, ReadMark } from "@/api/admin/hooks/connectionPage";
import type { APIRouteOperation } from "@/api/admin/types";
import { Button } from "@/components/ui/button";
import { SegmentField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { plural } from "@/lib/values";

type Op = Pick<ReadMark, "method" | "path">;

const METHODS = ["POST", "PUT", "PATCH", "DELETE"] as const;
type Method = (typeof METHODS)[number];
const keyOf = (o: Op) => `${o.method.toUpperCase()} ${o.path}`;
const LONGEST = 1024;

/** What is wrong with a path that somebody types, or "". */
export const pathProblem = (path: string): string => (/^\/[^\s?#]*$/.test(path) && !/\{[^}]*$|\{\}/.test(path) ? "" : "Type a path that starts with /, without a question mark and spaces.");

/** The calls that a path with parts in braces stands for. */
export function callsThatFit(paths: CalledPaths, op: Op): number {
  const parts = op.path.split(/\{[^}]*\}/).map((p) => p.replace(/[.*+?^$()|[\]\\{}]/g, "\\$&"));
  const fits = new RegExp(`^${parts.join("[^/]+")}$`);
  return paths.items.filter((p) => p.method === op.method && fits.test(p.path)).reduce((sum, p) => sum + p.calls, 0);
}

interface Props {
  /** What the API description knows. Empty: the path is typed. */
  operations: APIRouteOperation[];
  paths: CalledPaths;
  busy: boolean;
  error?: string;
  onClose: () => void;
  onAdd: (op: Op) => void;
}

function Typed({ op, onOp, paths }: { op: Op; onOp: (op: Op) => void; paths: CalledPaths }) {
  const path = op.path.trim();
  const fit = path && !pathProblem(path) ? callsThatFit(paths, { ...op, path }) : null;
  const before = paths.items.filter((p) => p.method === op.method && p.path.startsWith(path) && p.path !== path && !p.marked).slice(0, 3);
  const twice = paths.marks.some((m) => keyOf(m) === keyOf({ ...op, path }));
  return (
    <>
      <SegmentField label="Method" value={op.method as Method} onChange={(method) => onOp({ ...op, method })} options={METHODS.map((m) => ({ value: m, label: m }))} />
      <TextField
        label="Path"
        required
        code
        max={LONGEST}
        missing="Type the path."
        example="/reports/{id}/search"
        help="Starts with /. Put a part that changes in braces, such as /orders/{id}."
        value={op.path}
        onChange={(next) => onOp({ ...op, path: next })}
        check={(v) => pathProblem(v.trim()) || (twice ? "This operation is in the list already." : "")}
      />
      <div aria-live="polite" className="grid justify-items-start gap-1">
        {fit !== null && <p className="text-xs text-muted-foreground">{fit ? `${plural(fit, "call")} of the last 30 days ${fit === 1 ? "fits" : "fit"}.` : "No call of the last 30 days fits. Check the path."}</p>}
        {before.length > 0 && <p className="text-xs text-muted-foreground">Called before:</p>}
        {before.map((p) => <Button key={p.path} type="button" variant="link" wrap className="-ml-1 px-1 font-mono text-code wrap-anywhere" onClick={() => onOp({ ...op, path: p.path })}>{p.path}</Button>)}
      </div>
    </>
  );
}

/** Adds an operation that only reads though its method writes: from the API description, or by its path. */
export function AddReadOperation({ operations, paths, busy, error, onClose, onAdd }: Props) {
  const [op, setOp] = useState<Op>({ method: "POST", path: "" });
  const offered = operations.filter((o) => METHODS.includes(o.method.toUpperCase() as Method));
  const marked = new Set(paths.marks.map(keyOf));
  const known = operations.length > 0;
  return (
    <Sheet
      open
      title="Add an operation that only reads"
      dirty={op.path.trim() !== ""}
      busy={busy}
      onClose={onClose}
      onSubmit={() => onAdd({ method: op.method, path: op.path.trim() })}
      failure={error && `It was not added: ${error}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Adding…"}>Add</Button></>}
    >
      {known ? (
        <PickOneField
          label="Operation"
          required
          missing="Choose an operation."
          source={{
            word: ["operation", "operations"],
            placeholder: "Search by name or path",
            items: offered.map((o) => ({ id: keyOf(o), name: o.summary || o.operation_id || keyOf(o), detail: keyOf(o), words: o.operation_id, icon: List, reason: marked.has(keyOf(o)) ? "Added already" : undefined })),
            whenEmpty: "Every operation of this API reads.",
          }}
          value={op.path ? keyOf(op) : null}
          onChange={(id) => {
            const [method = "POST", path = ""] = id?.split(" ") ?? [];
            setOp({ method, path });
          }}
        />
      ) : <Typed op={op} onOp={setOp} paths={paths} />}
      <Note tone="warn" title="Add only an operation that changes nothing.">Draft runs can call it without permission to change data.</Note>
    </Sheet>
  );
}
