import { Fragment, useId, useState } from "react";
import { Plus } from "lucide-react";
import {
  useAttributeGroups,
  useChangeAttributes,
  useItemAttributes,
  type AttributeCard,
  type AttributeGroupView,
  type AttributeKind,
  type AttributeView,
} from "@/api/portal/hooks/attributes";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Label } from "@/components/ui/label";
import { cn } from "@/lib/utils";
import { AttributeEditor } from "./AttributeEditor";
import { AttributeValues, ManagersLock, PersonText } from "./AttributeValues";
import { attributeRef, KINDS, refusalText, shownValue, workPath } from "./attributeFormat";
import { groupChanges, heldEntries, refusedAttribute, type Draft, type DraftEntry } from "./attributeDraft";

// AttributesCard is an item's attributes on its own page (#3156, #3157), the
// same card on every kind: one card for each group it carries, with typed
// editors for someone who may set values and a list of them for a reader. Who
// may do what is the server's answer, and an attribute the reader may not see
// is not in it, so the card never mentions one.

export function AttributesCard({
  kind,
  id,
  onNavigate,
  narrow,
}: {
  kind: AttributeKind;
  id: string;
  onNavigate: (path: string) => void;
  /** In a side panel: one column, no card around each group. */
  narrow?: boolean;
}) {
  const card = useItemAttributes(kind, id).data;
  // Values typed and not saved stay with their item: another item starts clean.
  if (!card) return null;
  return <Groups key={`${kind}:${id}`} card={card} kind={kind} id={id} narrow={narrow} onNavigate={onNavigate} />;
}

interface CardProps {
  card: AttributeCard;
  kind: AttributeKind;
  id: string;
  narrow?: boolean;
  onNavigate: (path: string) => void;
}

function Groups({ card, kind, id, narrow, onNavigate }: CardProps) {
  const add = card.can_manage && card.addable.length > 0 ? <AddGroup card={card} kind={kind} id={id} /> : null;
  // A group with nothing in it for this reader is not shown to them; someone
  // who manages the item sees it, to take it off again.
  const groups = card.groups.filter((g) => card.can_manage || g.attributes.length > 0);
  if (groups.length === 0) return card.can_manage ? <NoGroups kind={kind} narrow={narrow} add={add} /> : null;
  // A project's groups each stand on their own, with Add attribute group under
  // them; elsewhere it shares the last group's row with Save.
  const apart = kind === "project";
  return (
    <div className="space-y-4" data-testid="attributes-card">
      {groups.map((g, i) => (
        <GroupCard key={g.key} group={g} card={card} kind={kind} id={id} narrow={narrow} onNavigate={onNavigate} beside={!apart && i === groups.length - 1 ? add : null} />
      ))}
      {apart && add}
    </div>
  );
}

/** Box is a group's card, or its section in a side panel. */
function Box({ narrow, title, action, children }: { narrow?: boolean; title: string; action?: React.ReactNode; children: React.ReactNode }) {
  const heading = useId();
  const Heading = narrow ? "h3" : "h2";
  return (
    <section aria-labelledby={heading} className={narrow ? "space-y-2" : "space-y-4 rounded-xl border bg-card p-5"}>
      <div className="flex items-center justify-between gap-2">
        <Heading id={heading} className={narrow ? "text-sm font-medium" : "text-base font-semibold"}>
          {title}
        </Heading>
        {action}
      </div>
      {children}
    </section>
  );
}

/** NoGroups is the card of an item with no group, for someone who may add one. */
function NoGroups({ kind, narrow, add }: { kind: AttributeKind; narrow?: boolean; add: React.ReactNode }) {
  const defined = useAttributeGroups(undefined, !add).data;
  const none = !add && defined?.length === 0;
  // Groups are defined and none of them is for this kind: there is nothing to say or add here.
  if (!add && !none) return null;
  return (
    <Box narrow={narrow} title="Attributes">
      <p className="text-sm text-muted-foreground">
        {none ? "No attribute groups are defined yet. An administrator adds them in Settings." : `No attribute groups on this ${KINDS[kind].noun}.`}
      </p>
      {add}
    </Box>
  );
}

/** AddGroup offers the groups the item can take and does not have. */
function AddGroup({ card, kind, id }: { card: AttributeCard; kind: AttributeKind; id: string }) {
  const change = useChangeAttributes(kind, id);
  const [refused, setRefused] = useState<{ label: string; says: string } | null>(null);
  const add = (g: AttributeCard["addable"][number]) => {
    setRefused(null);
    change.mutate({ add_group: g.key }, { onError: (e) => setRefused({ label: g.label, says: refusalText(e, "Try again.") }) });
  };
  return (
    <div className="space-y-3">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="sm" disabled={change.isPending}>
            <Plus />
            Add attribute group
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-72">
          <DropdownMenuLabel>Add attribute group</DropdownMenuLabel>
          {card.addable.map((g) => (
            <DropdownMenuItem key={g.key} className="flex-col items-start gap-0.5" onSelect={() => add(g)}>
              <span>{g.label}</span>
              {g.description && <span className="text-xs text-muted-foreground">{g.description}</span>}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      {refused && (
        <Alert variant="destructive">
          <AlertTitle>{refused.label} can&apos;t be added</AlertTitle>
          <AlertDescription>{refused.says}</AlertDescription>
        </Alert>
      )}
    </div>
  );
}

function GroupCard({ group, card, kind, id, narrow, onNavigate, beside }: CardProps & { group: AttributeGroupView; beside: React.ReactNode }) {
  const [removing, setRemoving] = useState(false);
  const remove =
    card.can_manage && !group.on_every_project ? (
      <Button variant="ghost" size="sm" onClick={() => setRemoving(true)}>
        Remove group
      </Button>
    ) : null;
  return (
    <Box narrow={narrow} title={group.label} action={remove}>
      {card.can_write ? (
        <GroupForm group={group} kind={kind} id={id} narrow={narrow} onNavigate={onNavigate} beside={beside} />
      ) : (
        <ReadGroup group={group} narrow={narrow} onNavigate={onNavigate} />
      )}
      {removing && <RemoveGroup group={group} kind={kind} id={id} onClose={() => setRemoving(false)} />}
    </Box>
  );
}

function RemoveGroup({ group, kind, id, onClose }: { group: AttributeGroupView; kind: AttributeKind; id: string; onClose: () => void }) {
  const change = useChangeAttributes(kind, id);
  const [clear, setClear] = useState(false);
  const values = group.held === 1 ? "Clear its value too" : `Clear its ${group.held} values too`;
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Remove {group.label}?</DialogTitle>
          <DialogDescription>Its values are kept, and adding the group again shows them.</DialogDescription>
        </DialogHeader>
        {group.held > 0 && (
          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={clear} onChange={(e) => setClear(e.target.checked)} />
            {values}
          </label>
        )}
        {change.error && (
          <Alert variant="destructive">
            <AlertDescription>{refusalText(change.error, "The group could not be removed")}</AlertDescription>
          </Alert>
        )}
        <DialogFooter>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={change.isPending} onClick={() => change.mutate({ remove_group: group.key, ...(clear ? { clear_values: true } : {}) }, { onSuccess: onClose })}>
            Remove
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** ReadGroup is a group for someone who reads it and sets nothing. */
function ReadGroup({ group, narrow, onNavigate }: { group: AttributeGroupView; narrow?: boolean; onNavigate: (path: string) => void }) {
  return (
    <dl className={cn("grid gap-x-4 gap-y-1.5 text-sm", narrow ? "grid-cols-[minmax(0,2fr)_minmax(0,3fr)]" : "grid-cols-[minmax(0,146px)_minmax(0,1fr)]")}>
      {group.attributes.map((a) => (
        <div key={a.key} className="contents">
          <dt className="text-muted-foreground">
            {a.label}
            {a.visibility === "managers" && <ManagersLock />}
          </dt>
          <dd className="min-w-0">
            {a.values.length === 0 ? <span className="text-muted-foreground">Not set</span> : <AttributeValues group={group.key} view={a} onNavigate={onNavigate} />}
            {a.missing && <MissingTag />}
          </dd>
        </div>
      ))}
    </dl>
  );
}

function MissingTag() {
  return (
    <Badge variant="warning" className="ml-2">
      Missing
    </Badge>
  );
}

type Refusal = { key?: string; says: string } | null;

/** GroupForm is a group's editors and one Save for what was changed in it. */
function GroupForm({
  group,
  kind,
  id,
  narrow,
  onNavigate,
  beside,
}: {
  group: AttributeGroupView;
  kind: AttributeKind;
  id: string;
  narrow?: boolean;
  onNavigate: (path: string) => void;
  /** Sits in the row with Save. */
  beside: React.ReactNode;
}) {
  const change = useChangeAttributes(kind, id);
  const [draft, setDraft] = useState<Draft>({});
  const [saved, setSaved] = useState(false);
  const [refusal, setRefusal] = useState<Refusal>(null);
  const edit = (a: AttributeView, entries: DraftEntry[]) => {
    setSaved(false);
    setDraft({ ...draft, [attributeRef(group.key, a.key)]: entries });
    if (refusal?.key === a.key) setRefusal(null);
  };
  const save = () => {
    setRefusal(null);
    change.mutate(
      { attributes: groupChanges(group, draft) },
      {
        onSuccess: () => {
          setDraft({});
          setSaved(true);
        },
        onError: (e) => {
          const says = refusalText(e, "The values could not be saved");
          setRefusal({ key: refusedAttribute(says, group), says });
        },
      },
    );
  };
  const touched = Object.keys(draft).length > 0;
  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        if (touched) save();
      }}
    >
      <div className={cn("grid gap-x-5 gap-y-4", !narrow && "sm:grid-cols-2")}>
        {group.attributes.map((a) => (
          <EditField
            key={a.key}
            group={group.key}
            view={a}
            entries={draft[attributeRef(group.key, a.key)]}
            refused={refusal?.key === a.key ? refusal.says : undefined}
            onChange={(entries) => edit(a, entries)}
            onNavigate={onNavigate}
          />
        ))}
      </div>
      {refusal && !refusal.key && (
        <Alert variant="destructive">
          <AlertDescription>{refusal.says}</AlertDescription>
        </Alert>
      )}
      <div className="flex flex-wrap items-start gap-2.5">
        {group.attributes.length > 0 && (
          <Button type="submit" size="sm" disabled={!touched || change.isPending}>
            Save
          </Button>
        )}
        {beside}
        {saved && (
          <span role="status" className="self-center text-sm text-muted-foreground">
            Saved
          </span>
        )}
      </div>
    </form>
  );
}

/** retiredOf is the retired options an item still holds for a choice. */
const retiredOf = (view: AttributeView) => (view.type === "choice" ? view.values.filter((v) => v.retired) : []);

/** FieldSays is what there is to know of an attribute's value: why it was refused, that it is needed, hidden or no longer offered. */
function FieldSays({ refused, empty, hidden, retired }: { refused?: string; empty: boolean; hidden: boolean; retired: boolean }) {
  return (
    <>
      {refused && (
        <p role="alert" className="text-xs text-destructive">
          {refused}
        </p>
      )}
      {empty && !refused && <p className="text-xs text-destructive">Required, and empty</p>}
      {hidden && <p className="text-xs text-muted-foreground">Set to a connection you cannot see</p>}
      {retired && <p className="text-xs text-muted-foreground">No longer offered. It stays until you choose another.</p>}
    </>
  );
}

/** EditField is one attribute: its label, its editor, and who set it last. */
function EditField({
  group,
  view,
  entries,
  refused,
  onChange,
  onNavigate,
}: {
  group: string;
  view: AttributeView;
  entries: DraftEntry[] | undefined;
  refused?: string;
  onChange: (entries: DraftEntry[]) => void;
  onNavigate: (path: string) => void;
}) {
  const id = useId();
  // The entries held are read once for each answer, so a box keeps its place
  // while it is typed in.
  const [held, setHeld] = useState(() => ({ view, entries: heldEntries(view) }));
  if (held.view !== view) setHeld({ view, entries: heldEntries(view) });
  const shown = entries ?? held.entries;
  const untouched = !entries;
  const retired = retiredOf(view);
  const emptyNow = !!view.missing && !shown.some((e) => e.text.trim() !== "");
  return (
    <div className="min-w-0 space-y-1" data-testid={`attribute-${view.key}`}>
      <div className="flex items-center">
        <Label htmlFor={id}>{view.label}</Label>
        {view.visibility === "managers" && <ManagersLock />}
        {view.missing && <MissingTag />}
      </div>
      <AttributeEditor attribute={view} id={id} entries={shown} onChange={onChange} invalid={!!refused || emptyNow} kept={retired.map((v) => ({ key: String(v.value), label: v.text ?? "" }))} />
      {view.help && <p className="text-xs text-muted-foreground">{view.help}</p>}
      <FieldSays refused={refused} empty={emptyNow} hidden={untouched && view.values.some((v) => v.hidden)} retired={untouched && retired.length > 0} />
      <UnderValue group={group} view={view} onNavigate={onNavigate} />
    </div>
  );
}

/** UnderValue is the line under a set attribute: all work with it, who sees it, and who set it last. */
function UnderValue({ group, view, onNavigate }: { group: string; view: AttributeView; onNavigate: (path: string) => void }) {
  if (view.values.length === 0) return null;
  const links = view.values.map((v) => ({ path: workPath(group, view, v), text: shownValue(view.type, { ...v, retired: false }) })).filter((l) => l.path);
  const parts = links.map((l) => (
    <button key={l.path} type="button" className="text-left text-primary hover:underline" onClick={() => onNavigate(l.path!)}>
      All work with {l.text}
    </button>
  ));
  if (view.visibility === "managers") parts.push(<span key="who">Managers only</span>);
  if (view.set_by) parts.push(<SetBy key="by" view={view} by={view.set_by} />);
  return (
    <p className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
      {parts.map((part, i) => (
        <Fragment key={part.key}>
          {i > 0 && " · "}
          {part}
        </Fragment>
      ))}
    </p>
  );
}

/** SetBy is who set an attribute last, and when. */
function SetBy({ view, by }: { view: AttributeView; by: string }) {
  const day = view.set_at ? new Date(view.set_at).toLocaleDateString(undefined, { month: "short", day: "numeric" }) : "";
  return (
    <span>
      <PersonText email={by} />
      {day && `, ${day}`}
    </span>
  );
}
