import { useId, useRef, useState } from "react";
import { History, ListChecks, Lock, Pencil, Plus, X } from "lucide-react";

import { toastWithUndo } from "@/api/changes";
import { useAttributeGroups, useChangeAttributes, useItemAttributes, type AttributeCard, type AttributeGroupView, type AttributeKind, type AttributeView } from "@/api/portal/hooks/attributes";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button, IconButton } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { AttributeGroupSheet, RemoveGroupSheet } from "./AttributeGroupSheet";
import { AttributeRead, LastChanged, plainValue } from "./AttributeRead";
import { FactLine } from "./FactLine";
import { KINDS, refusalText, workPath } from "./attributeFormat";

// The attributes of a thing on its own page (#3156, #3328): facts an
// administrator defined, such as a phase or a billing code. The server
// decides who reads and sets each one; one the reader may not see is not in
// its answer.

interface CardProps {
  kind: AttributeKind;
  id: string;
  onNavigate: (path: string) => void;
  /** In a side panel: one column, no card around each group. */
  narrow?: boolean;
  /** Shows when the attributes were changed, and by whom, where that is kept. */
  onSeeChanges?: () => void;
}

export function AttributesCard(props: CardProps) {
  const read = useItemAttributes(props.kind, props.id);
  if (read.data) return <Groups key={`${props.kind}:${props.id}`} {...props} card={read.data} />;
  if (read.isError) return <NotLoaded small what="The attributes" still="The saved values are not lost." onRetry={() => void read.refetch()} />;
  return props.narrow ? <LoadingRows rows={2} /> : <Card className="px-3.5 py-3"><LoadingRows rows={4} /></Card>;
}

type Asked = { group: string; what: "edit"; start?: string } | { group: string; what: "remove" };

function Groups({ card, kind, id, narrow, onNavigate, onSeeChanges }: CardProps & { card: AttributeCard }) {
  const [asked, setAsked] = useState<Asked | null>(null);
  const back = useRef<HTMLElement | null>(null);
  const open = (what: Asked) => {
    back.current = document.activeElement as HTMLElement | null;
    setAsked(what);
  };
  const close = () => {
    setAsked(null);
    setTimeout(() => back.current?.isConnected && back.current.focus(), 0);
  };
  // A group with nothing in it for this reader is shown to those who may take it off.
  const groups = card.groups.filter((g) => card.can_manage || g.attributes.length > 0);
  const add = card.can_manage && card.addable.length > 0 ? <AddGroup card={card} kind={kind} id={id} /> : null;
  const now = asked && groups.find((g) => g.key === asked.group);
  if (groups.length === 0) return card.can_manage ? <None kind={kind} narrow={narrow} add={add} /> : null;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3" data-testid="attributes-card">
      {groups.map((g) => (
        <GroupCard
          key={g.key}
          group={g}
          kind={kind}
          narrow={narrow}
          can={card.can_write}
          onEdit={(start) => open({ group: g.key, what: "edit", start })}
          onRemove={card.can_manage ? () => open({ group: g.key, what: "remove" }) : undefined}
          onNavigate={onNavigate}
          onSeeChanges={onSeeChanges}
        />
      ))}
      {add}
      {now && asked.what === "edit" && <AttributeGroupSheet kind={kind} id={id} group={now} version={card.version} start={asked.start} managers={onlyFor(kind)} onClose={close} />}
      {now && asked.what === "remove" && <RemoveGroupSheet kind={kind} id={id} group={now} onClose={close} />}
    </div>
  );
}

const onlyFor = (kind: AttributeKind) => (kind === "project" ? "Leads only" : "Managers only");

function None({ kind, narrow, add }: { kind: AttributeKind; narrow?: boolean; add: React.ReactNode }) {
  const { data } = useAttributeGroups(undefined, !add);
  const undefinedYet = !add && data?.length === 0;
  // Groups are set up and none of them is for this kind: there is nothing to say or add.
  if (!add && !undefinedYet) return null;
  const said = (
    <Say small icon={ListChecks} title="No attributes yet" actions={add}>
      {undefinedYet ? "Attributes label projects, assets and files with facts such as a phase or a billing code. An administrator sets them up in Settings." : `Attributes are facts such as a phase or a billing code. They come in groups. Choose the group that fits this ${KINDS[kind].noun}.`}
    </Say>
  );
  return narrow ? said : <Card className="px-3.5 py-3">{said}</Card>;
}

/** The groups that fit the thing and are not on it. */
function AddGroup({ card, kind, id }: { card: AttributeCard; kind: AttributeKind; id: string }) {
  const change = useChangeAttributes(kind, id);
  const add = (g: AttributeCard["addable"][number]) =>
    change.mutate({ add_group: g.key }, {
      onSuccess: () => toastWithUndo(`“${g.label}” added`, () => change.mutateAsync({ remove_group: g.key }), () => undefined),
      onError: (e) => toast({ text: `“${g.label}” was not added: ${refusalText(e, "try again.")}` }),
    });
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="outline" className="justify-self-start" busy={change.isPending && "Adding…"}><Plus aria-hidden />Add attribute group</Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-72">
        {card.addable.map((g) => (
          <DropdownMenuItem key={g.key} className="flex-col items-start gap-0.5" onSelect={() => add(g)}>
            <span className="font-medium">{g.label}</span>
            {g.description && <span className="text-xs text-muted-foreground">{g.description}</span>}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function GroupCard({ group, kind, narrow, can, onEdit, onRemove, onNavigate, onSeeChanges }: {
  group: AttributeGroupView;
  kind: AttributeKind;
  narrow?: boolean;
  can: boolean;
  onEdit: (start?: string) => void;
  onRemove?: () => void;
  onNavigate: (path: string) => void;
  onSeeChanges?: () => void;
}) {
  const heading = useId();
  const [Heading, look] = narrow ? (["h3", "ghost"] as const) : (["h2", "outline"] as const);
  const none = group.attributes.length === 0;
  const body = (
    <>
      <div className="flex items-center gap-1.5">
        <Heading id={heading} className="min-w-0 flex-1 font-semibold wrap-anywhere">{group.label}<Needed group={group} /></Heading>
        {can && !none && <Button type="button" variant={look} aria-label={`Edit ${group.label}`} onClick={() => onEdit()}><Pencil aria-hidden />Edit</Button>}
        <GroupMenu group={group} kind={kind} onSeeChanges={onSeeChanges} onRemove={onRemove} />
      </div>
      {none
        ? <p className="text-muted-foreground">Nothing in this group is shown to you.</p>
        : <dl className="@container divide-y border-t">{group.attributes.map((a) => <AttributeLine key={a.key} group={group.key} view={a} narrow={narrow} can={can} managers={onlyFor(kind)} onEdit={() => onEdit(a.key)} onNavigate={onNavigate} />)}</dl>}
      {group.held > 0 ? <LastChanged attributes={group.attributes} /> : !none && !can && <p className="text-xs text-muted-foreground">Nothing is filled in yet</p>}
    </>
  );
  const shared = { role: "region", "aria-labelledby": heading } as const;
  return narrow ? <section {...shared} className="grid grid-cols-[minmax(0,1fr)] gap-2">{body}</section> : <Card {...shared} className="gap-2.5 px-3.5 py-3">{body}</Card>;
}

function GroupMenu({ group, kind, onSeeChanges, onRemove }: { group: AttributeGroupView; kind: AttributeKind; onSeeChanges?: () => void; onRemove?: () => void }) {
  return (
    <ActionMenu
      label={`More for ${group.label}`}
      groups={[
        onSeeChanges ? [{ id: "changes", label: "See what changed", icon: History, onSelect: onSeeChanges }] : [],
        onRemove ? [{ id: "remove", label: "Remove the group…", icon: X, reason: whyKept(group, kind), onSelect: onRemove }] : [],
      ]}
    />
  );
}

const whyKept = (group: AttributeGroupView, kind: AttributeKind) => (group.on_every_project && kind === "project" ? "An administrator put it on every project" : undefined);

function Needed({ group }: { group: AttributeGroupView }) {
  const n = group.attributes.filter((a) => a.missing).length;
  return n > 0 && <span className="ml-1.5 text-xs font-normal text-warn">{n} needed</span>;
}

const LINK = "min-h-6 rounded-sm text-link outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:inline-flex max-md:min-h-11 max-md:items-center";

function AttributeLine({ group, view, narrow, can, managers, onEdit, onNavigate }: { group: string; view: AttributeView; narrow?: boolean; can: boolean; managers: string; onEdit: () => void; onNavigate: (path: string) => void }) {
  const found = view.values.map((v) => ({ path: workPath(group, view, v), says: view.type === "person" ? v.text : plainValue(view, v) })).filter((l): l is { path: string; says: string } => Boolean(l.path));
  return (
    <FactLine
      narrow={narrow}
      name={<>{view.label}{view.visibility === "managers" && <span className="flex items-center gap-1 text-xs"><Lock aria-hidden className="size-3" />{managers}</span>}</>}
      side={can && (view.missing
        ? <Button type="button" variant="outline" aria-label={`Fill it in: ${view.label}`} onClick={onEdit}>Fill it in</Button>
        : <IconButton label={`Change ${view.label}`} variant="ghost" onClick={onEdit}><Pencil aria-hidden /></IconButton>)}
    >
      <div className="flex flex-wrap items-start justify-between gap-x-3 max-md:items-center">
        <div className="max-w-full min-w-0"><AttributeRead view={view} /></div>
        {found.length > 0 && <span className="flex flex-wrap gap-x-3 text-xs">{found.slice(0, 5).map((l) => <a key={l.path} className={LINK} href={inBase(l.path)} aria-label={found.length === 1 ? `All work with this: ${l.says}` : undefined} onClick={openHere(() => onNavigate(l.path))}>{found.length === 1 ? "All work with this" : `All work with ${l.says}`}</a>)}</span>}
      </div>
    </FactLine>
  );
}
