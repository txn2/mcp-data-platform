import { useState } from "react";
import { Plus, X } from "lucide-react";
import { useMergeOption } from "@/api/portal/hooks/attributeAdmin";
import type { AttributeDefinition, AttributeKind, AttributeOption } from "@/api/portal/hooks/attributes";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { errorText } from "@/pages/projects/projectFormat";
import { counted } from "./catalogWords";

// OptionsEditor is what a choice offers (#3156): each option with its other
// spellings and how many items hold it. An option is renamed, retired or
// merged into another; one that is held is never deleted.

/** An option being edited; one with no key is new. */
export interface OptionDraft extends Omit<AttributeOption, "key" | "aliases"> {
  row: number;
  key?: string;
  /** The other spellings as they are typed, with commas between. */
  also: string;
}

let rows = 0;
export const optionDraft = (o?: AttributeOption): OptionDraft => ({ row: ++rows, ...o, label: o?.label ?? "", also: (o?.aliases ?? []).join(", ") });

export const aliasesOf = (o: OptionDraft): string[] =>
  o.also
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);

type Asking = { what: "retire" | "merge"; option: OptionDraft } | null;

export function OptionsEditor({
  options,
  onChange,
  attribute,
  group,
  kinds,
}: {
  options: OptionDraft[];
  onChange: (options: OptionDraft[]) => void;
  /** The attribute as it is saved, when it is: what a merge acts on. */
  attribute?: AttributeDefinition;
  group: string;
  kinds: AttributeKind[];
}) {
  const [editing, setEditing] = useState<number | null>(null);
  const [asking, setAsking] = useState<Asking>(null);
  const change = (row: number, patch: Partial<OptionDraft>) => onChange(options.map((o) => (o.row === row ? { ...o, ...patch } : o)));
  const add = () => onChange([...options, optionDraft()]);
  return (
    <fieldset className="space-y-2">
      <legend className="mb-1 text-sm font-medium">Options</legend>
      {options.length > 0 && (
        <div className="overflow-hidden rounded-lg border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Option</TableHead>
                <TableHead>Held by</TableHead>
                <TableHead>
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {options.map((o) => (
                <TableRow key={o.row}>
                  <TableCell className="whitespace-normal">
                    {o.key && editing !== o.row ? <Shown option={o} /> : <Boxes option={o} onChange={(patch) => change(o.row, patch)} />}
                  </TableCell>
                  <TableCell className="tabular-nums">{o.key ? (o.uses ?? 0).toLocaleString() : ""}</TableCell>
                  <TableCell className="text-right">
                    {o.key ? (
                      <Actions
                        option={o}
                        editing={editing === o.row}
                        mergeable={!!attribute && options.filter((x) => x.key && !x.retired).length > 1}
                        onEdit={() => setEditing(editing === o.row ? null : o.row)}
                        onAsk={(what) => setAsking({ what, option: o })}
                        onRestore={() => change(o.row, { retired: false })}
                      />
                    ) : (
                      <Button type="button" variant="ghost" size="icon-xs" aria-label={`Remove ${o.label || "the new option"}`} onClick={() => onChange(options.filter((x) => x.row !== o.row))}>
                        <X />
                      </Button>
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
      <Button type="button" variant="outline" size="sm" onClick={add}>
        <Plus />
        Add option
      </Button>
      {asking?.what === "retire" && (
        <RetireDialog
          option={asking.option}
          kinds={kinds}
          onClose={() => setAsking(null)}
          onRetire={() => {
            change(asking.option.row, { retired: true });
            setAsking(null);
          }}
        />
      )}
      {asking?.what === "merge" && attribute && (
        <MergeDialog
          option={asking.option}
          others={options.filter((o) => o.key && !o.retired && o.row !== asking.option.row)}
          group={group}
          attribute={attribute.key}
          kinds={kinds}
          onClose={() => setAsking(null)}
          onMerged={(into, saved) => {
            // Only the two options change: what else is being edited stays as typed.
            const now = saved.options?.find((o) => o.key === into);
            onChange(options.filter((o) => o.row !== asking.option.row).map((o) => (o.key === into && now ? { ...o, also: now.aliases.join(", "), uses: (o.uses ?? 0) + (asking.option.uses ?? 0) } : o)));
            setAsking(null);
          }}
        />
      )}
    </fieldset>
  );
}

function Shown({ option: o }: { option: OptionDraft }) {
  return (
    <>
      <div>{o.label}</div>
      {o.also && <div className="text-xs text-muted-foreground">Also {o.also}</div>}
      {o.retired && <Badge variant="muted">Retired</Badge>}
    </>
  );
}

function Boxes({ option: o, onChange }: { option: OptionDraft; onChange: (patch: Partial<OptionDraft>) => void }) {
  return (
    <div className="space-y-1.5">
      <Input aria-label="Option name" placeholder="Name" value={o.label} onChange={(e) => onChange({ label: e.target.value })} />
      <Input aria-label={`Other spellings of ${o.label || "the new option"}`} placeholder="Other spellings, with commas between" value={o.also} onChange={(e) => onChange({ also: e.target.value })} />
    </div>
  );
}

function Actions({
  option: o,
  editing,
  mergeable,
  onEdit,
  onAsk,
  onRestore,
}: {
  option: OptionDraft;
  editing: boolean;
  mergeable: boolean;
  onEdit: () => void;
  onAsk: (what: "retire" | "merge") => void;
  onRestore: () => void;
}) {
  const link = "text-sm text-primary hover:underline";
  if (o.retired) {
    return (
      <button type="button" className={link} aria-label={`Restore ${o.label}`} onClick={onRestore}>
        Restore
      </button>
    );
  }
  return (
    <span className="inline-flex gap-2 whitespace-nowrap">
      <button type="button" className={link} aria-label={`${editing ? "Done with" : "Edit"} ${o.label}`} onClick={onEdit}>
        {editing ? "Done" : "Edit"}
      </button>
      {mergeable && (
        <button type="button" className={link} aria-label={`Merge ${o.label}`} onClick={() => onAsk("merge")}>
          Merge
        </button>
      )}
      <button type="button" className={link} aria-label={`Retire ${o.label}`} onClick={() => onAsk("retire")}>
        Retire
      </button>
    </span>
  );
}

function RetireDialog({ option, kinds, onClose, onRetire }: { option: OptionDraft; kinds: AttributeKind[]; onClose: () => void; onRetire: () => void }) {
  const n = option.uses ?? 0;
  const keeps = n === 0 ? "Nothing holds it." : `${counted(n, kinds)} ${n === 1 ? "keeps" : "keep"} it.`;
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-sm">
        <DialogHeader>
          <DialogTitle>Retire {option.label}?</DialogTitle>
          <DialogDescription>{keeps} Nobody can choose it once you save.</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={onRetire}>Retire</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function MergeDialog({
  option,
  others,
  group,
  attribute,
  kinds,
  onClose,
  onMerged,
}: {
  option: OptionDraft;
  others: OptionDraft[];
  group: string;
  attribute: string;
  kinds: AttributeKind[];
  onClose: () => void;
  onMerged: (into: string, saved: AttributeDefinition) => void;
}) {
  const merge = useMergeOption();
  const [into, setInto] = useState(others[0]?.key ?? "");
  const target = others.find((o) => o.key === into)?.label ?? "";
  const n = option.uses ?? 0;
  const changes = n === 0 ? "" : `${counted(n, kinds)} ${n === 1 ? "changes" : "change"} from ${option.label} to ${target}. `;
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-sm">
        <DialogHeader>
          <DialogTitle>Merge {option.label}</DialogTitle>
        </DialogHeader>
        <div className="space-y-1">
          <Label htmlFor="merge-into">Into</Label>
          <select id="merge-into" className="h-9 w-full rounded-md border bg-background px-2 text-sm" value={into} onChange={(e) => setInto(e.target.value)}>
            {others.map((o) => (
              <option key={o.key} value={o.key}>
                {o.label}
              </option>
            ))}
          </select>
        </div>
        <DialogDescription>
          {changes}“{option.label}” and its other spellings then mean {target}.
        </DialogDescription>
        {merge.error && (
          <Alert variant="destructive">
            <AlertDescription>{errorText(merge.error, "The options could not be merged")}</AlertDescription>
          </Alert>
        )}
        <DialogFooter>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={!into || merge.isPending} onClick={() => merge.mutate({ group, attribute, from: option.key!, into }, { onSuccess: (saved) => onMerged(into, saved) })}>
            Merge
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
