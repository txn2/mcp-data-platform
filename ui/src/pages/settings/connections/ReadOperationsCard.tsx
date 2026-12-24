import { useState } from "react";
import { TriangleAlert } from "lucide-react";
import { useAddReadOperation, useAPIRouteConnections, useReadOperations, useRemoveReadOperation, type ReadOperation } from "@/api/admin/hooks";
import type { APIRouteConnectionList, APIRouteOperation } from "@/api/admin/types";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { cn } from "@/lib/utils";

// ReadOperationsCard is an api connection's operations that only read though
// their method writes (#2921), which a draft run calls without permission to
// write.

const METHODS = ["POST", "PUT", "PATCH", "DELETE"];
/** The most operations the dialog's search lists at once. */
const SHOWN = 50;

type Op = Pick<APIRouteOperation, "method" | "path">;
const keyOf = (o: Op) => `${o.method.toUpperCase()} ${o.path}`;

/** operationsOf is what a connection's catalog declares, none without one. */
function operationsOf(list: APIRouteConnectionList | undefined, connection: string): APIRouteOperation[] {
  return list?.connections.find((c) => c.name === connection)?.operations ?? [];
}

export function ReadOperationsCard({ connectionName, readOnly }: { connectionName: string; readOnly: boolean }) {
  const marked = useReadOperations(connectionName);
  const routes = useAPIRouteConnections();
  const [adding, setAdding] = useState(false);
  const catalog = operationsOf(routes.data, connectionName);
  const ops = marked.data?.operations ?? [];
  return (
    <SectionCard
      title="Operations that only read"
      data-testid="read-operations"
      action={
        !readOnly && (
          <Button size="sm" variant="outline" disabled={routes.isLoading} onClick={() => setAdding(true)}>
            Add operation
          </Button>
        )
      }
    >
      <div className="space-y-3">
        <p className="text-sm text-muted-foreground">A draft run may call these without permission to write, though they use POST.</p>
        {marked.isLoading && <p className="text-sm text-muted-foreground">Loading…</p>}
        {marked.error && (
          <Alert variant="destructive">
            <AlertDescription>The operations could not be read.</AlertDescription>
          </Alert>
        )}
        {marked.data && ops.length === 0 && (
          <p className="text-sm">No operations added. A draft run needs permission to write before it can make any POST, PUT, PATCH or DELETE call here.</p>
        )}
        {ops.length > 0 && (
          <ul className="divide-y rounded-md border">
            {ops.map((op) => (
              <OperationRow key={keyOf(op)} connectionName={connectionName} op={op} catalog={catalog} readOnly={readOnly} />
            ))}
          </ul>
        )}
      </div>
      {adding && <AddOperationDialog connectionName={connectionName} catalog={catalog} added={ops} onClose={() => setAdding(false)} />}
    </SectionCard>
  );
}

function OperationRow({ connectionName, op, catalog, readOnly }: { connectionName: string; op: ReadOperation; catalog: APIRouteOperation[]; readOnly: boolean }) {
  const remove = useRemoveReadOperation(connectionName);
  const known = catalog.find((c) => keyOf(c) === keyOf(op));
  const on = new Date(op.added_at).toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });
  return (
    <li className="flex flex-wrap items-center gap-2 px-3 py-2 text-sm">
      <Badge variant="secondary">{op.method}</Badge>
      <code className="min-w-0 font-mono text-xs break-all">{op.path}</code>
      {known && <span className="text-xs text-muted-foreground">{known.operation_id}</span>}
      {!known && catalog.length > 0 && <Badge variant="warning">Not in the catalog</Badge>}
      <span className="ml-auto text-xs text-muted-foreground">
        Added by {op.added_by}, {on}
      </span>
      {!readOnly && (
        <Button size="sm" variant="ghost" disabled={remove.isPending} aria-label={`Remove ${keyOf(op)}`} onClick={() => remove.mutate(op)}>
          Remove
        </Button>
      )}
      {remove.error && <p className="basis-full text-xs text-destructive">{remove.error.message}</p>}
    </li>
  );
}

function AddOperationDialog({ connectionName, catalog, added, onClose }: { connectionName: string; catalog: APIRouteOperation[]; added: Op[]; onClose: () => void }) {
  const add = useAddReadOperation(connectionName);
  const [op, setOp] = useState<Op>({ method: "POST", path: "" });
  const chosen = { method: op.method, path: op.path.trim() };
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>Add an operation that only reads</DialogTitle>
        </DialogHeader>
        <div className="min-w-0 space-y-4">
          {catalog.length > 0 ? <FromCatalog catalog={catalog} added={added} op={op} onOp={setOp} /> : <ByHand op={op} onOp={setOp} />}
          <Alert variant="warning">
            <TriangleAlert aria-hidden />
            <AlertDescription>Add only an operation that changes nothing. If it does write, a draft run will write without asking.</AlertDescription>
          </Alert>
          {add.error && (
            <Alert variant="destructive">
              <AlertDescription>{add.error.message}</AlertDescription>
            </Alert>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={chosen.path === "" || add.isPending} onClick={() => add.mutate(chosen, { onSuccess: onClose })}>
            Add operation
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function FromCatalog({ catalog, added, op, onOp }: { catalog: APIRouteOperation[]; added: Op[]; op: Op; onOp: (o: Op) => void }) {
  const [q, setQ] = useState("");
  const held = new Set(added.map(keyOf));
  const text = q.trim().toLowerCase();
  const matches = catalog.filter(
    (c) => METHODS.includes(c.method.toUpperCase()) && !held.has(keyOf(c)) && `${keyOf(c)} ${c.operation_id} ${c.summary ?? ""}`.toLowerCase().includes(text),
  );
  return (
    <div className="space-y-2">
      <Label htmlFor="read-operation">Operation</Label>
      <Input id="read-operation" value={q} placeholder="Search" onChange={(e) => setQ(e.target.value)} />
      {matches.length === 0 ? (
        <p className="text-sm text-muted-foreground">No operation matches.</p>
      ) : (
        <ul className="max-h-64 divide-y overflow-y-auto rounded-md border" aria-label="Operations">
          {matches.slice(0, SHOWN).map((c) => (
            <li key={`${c.spec ?? ""} ${keyOf(c)}`}>
              <button
                type="button"
                aria-pressed={keyOf(op) === keyOf(c)}
                className={cn("flex w-full flex-wrap items-center gap-2 px-3 py-2 text-left text-sm hover:bg-muted/50", keyOf(op) === keyOf(c) && "bg-primary/10")}
                onClick={() => onOp({ method: c.method.toUpperCase(), path: c.path })}
              >
                <Badge variant="secondary">{c.method.toUpperCase()}</Badge>
                <code className="min-w-0 font-mono text-xs break-all">{c.path}</code>
                <span className="ml-auto text-xs text-muted-foreground">{c.operation_id}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {matches.length > SHOWN && <p className="text-xs text-muted-foreground">Showing {SHOWN} of {matches.length}. Search to narrow them.</p>}
    </div>
  );
}

function ByHand({ op, onOp }: { op: Op; onOp: (o: Op) => void }) {
  return (
    <div className="space-y-2">
      <p className="text-sm text-muted-foreground">This connection has no catalog to choose from.</p>
      <div className="flex gap-2">
        <div className="space-y-1.5">
          <Label htmlFor="read-method">Method</Label>
          <Select value={op.method} onValueChange={(method) => onOp({ ...op, method })}>
            <SelectTrigger id="read-method" className="w-28">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {METHODS.map((m) => (
                <SelectItem key={m} value={m}>
                  {m}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="min-w-0 flex-1 space-y-1.5">
          <Label htmlFor="read-path">Path</Label>
          <Input id="read-path" className="font-mono" placeholder="/reports/{id}/search" value={op.path} onChange={(e) => onOp({ ...op, path: e.target.value })} />
        </div>
      </div>
    </div>
  );
}
