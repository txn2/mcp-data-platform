import { useState } from "react";
import { Plus, Tags } from "lucide-react";
import { useAttributeCatalog, useOrderAttributes, useOrderGroups, type AlikeName } from "@/api/portal/hooks/attributeAdmin";
import type { AttributeDefinition, AttributeGroup } from "@/api/portal/hooks/attributes";
import { ManagersLock } from "@/components/attributes/AttributeValues";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { errorText } from "@/pages/projects/projectFormat";
import { SettingsCard } from "../panels";
import { SettingsWait } from "../settingsChrome";
import { AttributeDialog } from "./AttributeDialog";
import { GroupDeleted, useGroupDelete } from "./DeleteGroup";
import { GroupDialog } from "./GroupDialog";
import { SortableList, useSortableRow } from "./Sortable";
import { appliesWords, counted, optionWords, typeWords } from "./catalogWords";

// AttributesSettingsCard is Settings > Attributes (#3156, #3157): the groups of
// details an administrator defines, in the order every page shows them, each
// with its attributes, who sees them and how widely they are held.

type Open = { group?: AttributeGroup; attribute?: AttributeDefinition; what: "group" | "attribute" } | null;

/** named is what a name in use opens: the group or the attribute it names. */
function named(groups: AttributeGroup[], n: AlikeName): Open {
  const group = groups.find((g) => g.label === n.group);
  if (!group) return null;
  if (!n.attribute) return { what: "group", group };
  const attribute = group.attributes.find((a) => a.label === n.attribute);
  return attribute ? { what: "attribute", group, attribute } : null;
}

export function AttributesSettingsCard({ isReadOnly }: { isReadOnly: boolean }) {
  const { data, isLoading, error, refetch } = useAttributeCatalog();
  const order = useOrderGroups();
  const [open, setOpen] = useState<Open>(null);
  const [deleted, setDeleted] = useState("");
  const groups = data ?? [];
  const show = (o: Open) => {
    setDeleted("");
    setOpen(o);
  };
  const add = isReadOnly || !data ? null : (
    <Button size="sm" onClick={() => show({ what: "group" })}>
      <Plus />
      New group
    </Button>
  );
  return (
    <SettingsCard icon={Tags} title="Attributes" description="Groups of details that projects and other work can carry, such as a billing code, a contact or a review date." action={add}>
      <div className="space-y-4">
        {(isLoading || !data) && <SettingsWait what="The attribute groups" failed={!!error} onRetry={() => void refetch()} />}
        <Failure error={order.error} />
        {deleted && <GroupDeleted label={deleted} />}
        {data && groups.length === 0 && <p className="text-sm text-muted-foreground">No groups yet. Add one to give projects details your team can search and filter by.</p>}
        <SortableList keys={groups.map((g) => g.key)} onOrder={(keys) => order.mutate(keys)}>
          {groups.map((g) => (
            <GroupSection key={g.key} group={g} isReadOnly={isReadOnly} onOpen={show} onDeleted={setDeleted} />
          ))}
        </SortableList>
      </div>
      <OpenDialog open={open} onClose={() => setOpen(null)} onUse={(n) => setOpen(named(groups, n))} />
    </SettingsCard>
  );
}

/** OpenDialog is the group or the attribute being made or changed. */
function OpenDialog({ open, onClose, onUse }: { open: Open; onClose: () => void; onUse: (n: AlikeName) => void }) {
  if (!open) return null;
  const { what, group, attribute } = open;
  if (what === "group") return <GroupDialog key={group?.key ?? "new"} group={group} onClose={onClose} onUse={onUse} />;
  if (!group) return null;
  return <AttributeDialog key={`${group.key}.${attribute?.key ?? ""}`} group={group} attribute={attribute} onClose={onClose} onUse={onUse} />;
}

function Failure({ error }: { error: Error | null }) {
  if (!error) return null;
  return (
    <Alert variant="destructive">
      <AlertDescription>{errorText(error, "The attributes could not be read")}</AlertDescription>
    </Alert>
  );
}

interface GroupSectionProps {
  group: AttributeGroup;
  isReadOnly: boolean;
  onOpen: (o: Open) => void;
  onDeleted: (label: string) => void;
}

function GroupSection({ group: g, isReadOnly, onOpen, onDeleted }: GroupSectionProps) {
  const row = useSortableRow(g.key, g.label);
  const remove = useGroupDelete(g, onDeleted);
  return (
    <section ref={row.ref} style={row.style} aria-labelledby={`group-${g.key}`} className="space-y-3 rounded-xl border bg-card p-4">
      <div className="flex flex-wrap items-center gap-2">
        {!isReadOnly && row.grip}
        <h3 id={`group-${g.key}`} className="text-[15px] font-semibold">
          {g.label}
        </h3>
        {g.on_every_project && <Badge variant="secondary">On every project</Badge>}
        {!isReadOnly && (
          <span className="flex flex-wrap gap-1 sm:ml-auto">
            <Button size="sm" variant="outline" onClick={() => onOpen({ what: "attribute", group: g })}>
              <Plus />
              Add attribute
            </Button>
            <Button size="sm" variant="ghost" aria-label={`Edit group ${g.label}`} onClick={() => onOpen({ what: "group", group: g })}>
              Edit group
            </Button>
            {remove.button}
          </span>
        )}
      </div>
      <p className="text-sm text-muted-foreground">{[g.description, appliesWords(g)].filter(Boolean).join(" · ")}</p>
      {g.attributes.length > 0 && <AttributesTable group={g} isReadOnly={isReadOnly} onEdit={(attribute) => onOpen({ what: "attribute", group: g, attribute })} />}
      {remove.refusal}
      {remove.confirm}
    </section>
  );
}

function AttributesTable({ group, isReadOnly, onEdit }: { group: AttributeGroup; isReadOnly: boolean; onEdit: (a: AttributeDefinition) => void }) {
  const order = useOrderAttributes();
  return (
    <div className="overflow-hidden rounded-lg border">
      <Failure error={order.error} />
      <SortableList keys={group.attributes.map((a) => a.key)} onOrder={(keys) => order.mutate({ group: group.key, keys })}>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Attribute</TableHead>
              <TableHead>Type</TableHead>
              <TableHead>Who sees it</TableHead>
              <TableHead>In lists</TableHead>
              <TableHead>Held by</TableHead>
              {!isReadOnly && (
                <TableHead>
                  <span className="sr-only">Actions</span>
                </TableHead>
              )}
            </TableRow>
          </TableHeader>
          <TableBody>
            {group.attributes.map((a) => (
              <AttributeRow key={a.key} group={group} attribute={a} onEdit={isReadOnly ? undefined : () => onEdit(a)} />
            ))}
          </TableBody>
        </Table>
      </SortableList>
    </div>
  );
}

/** AttributeName is an attribute's label, whether it is retired, and under it what it asks or offers. */
function AttributeName({ attribute: a }: { attribute: AttributeDefinition }) {
  const under = [a.required && "Required", a.type === "choice" && optionWords(a)].filter(Boolean).join(" · ");
  return (
    <div className="min-w-0">
      <span className="font-medium">{a.label}</span>
      {a.retired && (
        <Badge variant="muted" className="ml-2">
          Retired
        </Badge>
      )}
      {under && <div className="text-xs text-muted-foreground">{under}</div>}
    </div>
  );
}

function AttributeRow({ group, attribute: a, onEdit }: { group: AttributeGroup; attribute: AttributeDefinition; onEdit?: () => void }) {
  const row = useSortableRow(a.key, a.label);
  return (
    <TableRow ref={row.ref} style={row.style} className={a.retired ? "text-muted-foreground" : ""}>
      <TableCell className="whitespace-normal">
        <div className="flex items-start gap-1.5">
          {onEdit && row.grip}
          <AttributeName attribute={a} />
        </div>
      </TableCell>
      <TableCell>{typeWords(a)}</TableCell>
      <TableCell>
        {a.visibility === "managers" ? "Managers" : "Readers"}
        {a.visibility === "managers" && <ManagersLock />}
      </TableCell>
      <TableCell>{a.show_in_lists ? "Yes" : ""}</TableCell>
      <TableCell>{counted(a.uses ?? 0, group.kinds)}</TableCell>
      {onEdit && (
        <TableCell className="text-right">
          <Button variant="ghost" size="sm" aria-label={`Edit ${a.label}`} onClick={onEdit}>
            Edit
          </Button>
        </TableCell>
      )}
    </TableRow>
  );
}
