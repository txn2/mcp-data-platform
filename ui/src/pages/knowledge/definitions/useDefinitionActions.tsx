import { useState, type ReactNode } from "react";
import { FolderInput, Link, Merge, Pencil, Trash2 } from "lucide-react";

import { useOneDefinition } from "@/api/portal/hooks/definitions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import type { Action } from "@/components/ui/action-menu";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import type { PickItem } from "@/lib/picker";
import { plural } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { thingPath } from "../parts/catalogPlaces";
import { orSay } from "../parts/sending";
import { JoinForm, MoveForm, PutForm, type Known } from "./DefinitionForms";
import { useDefinitionWriting, type DefinitionWriting } from "./useDefinitionWriting";
import { isGlossary, quoted, sayInside, sayPlaces, sayTwice, WORDS } from "./words";

type Asked = { what: "put" | "move" | "delete"; about: Known } | { what: "join"; about: Known; into?: PickItem };

function groupLost({ children, parent_name: up }: Known): string {
  if (!children) return "This group is empty.";
  return `Its contents are kept: ${sayInside(children)} ${children === 1 ? "moves" : "move"} to ${up ? quoted(up) : "the top level"}.`;
}

function tablesLost(about: Known): string {
  const { kind, tables } = about;
  if (!tables) return "No tables are assigned to it.";
  const [stay, have] = tables === 1 ? ["table is not changed", "has"] : [`${sayPlaces(about)} are not changed`, "have"];
  return `Its ${stay}${kind === "domain" ? `, but ${have} no domain afterwards` : ""}.`;
}

function placesLost(about: Known): string {
  const places = sayPlaces(about);
  return places ? `It is removed from ${places}. The data is not changed.` : "It is not used on any table or column.";
}

/** What goes with it, and what stays. */
function sayLost(about: Known): string {
  if (about.kind === "glossary_node") return groupLost(about);
  const lost = WORDS[about.kind].tables ? tablesLost(about) : placesLost(about);
  return about.description ? `${lost} Its definition is also deleted.` : lost;
}

function AskedForm({ asked, onJoined, ...form }: { asked: Asked; writing: DefinitionWriting; onClose: () => void; onJoined: (reference: string) => void }) {
  if (asked.what === "put") return <PutForm {...form} about={asked.about} />;
  if (asked.what === "move") return <MoveForm {...form} about={asked.about} />;
  if (asked.what === "join") return <JoinForm {...form} about={asked.about} into={asked.into} onJoined={onJoined} />;
  return null;
}

/** Says that names are there twice when the entries of a group move up. */
function GroupLost({ about }: { about: Known }) {
  const { data } = useOneDefinition(about.reference);
  const twice = sayTwice(data?.twice_after_delete ?? []);
  return <p>{groupLost(about)}{twice && ` ${twice}`}</p>;
}

function DeleteQuestion({ about, onClose, onDelete }: { about?: Known; onClose: () => void; onDelete: (about: Known) => Promise<void> }) {
  if (!about) return null;
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Delete ${quoted(about.name)}?`}
      description={about.kind === "glossary_node" && about.children > 0 ? <GroupLost about={about} /> : <p>{sayLost(about)}</p>}
      confirmLabel={`Delete ${WORDS[about.kind].one}`}
      busyLabel="Deleting…"
      cancelLabel="Cancel"
      destructive
      onConfirm={() => orSay(`The ${WORDS[about.kind].one} could not be deleted`, () => onDelete(about))}
    />
  );
}

export interface DefinitionActions {
  writing: DefinitionWriting;
  ask: (asked: Asked) => void;
  dialogs: ReactNode;
}

/** What is done with a definition, the same from its list and from its page. */
export function useDefinitionActions({ onDeleted, onJoined = () => undefined }: { onDeleted?: () => void; onJoined?: (reference: string) => void } = {}): DefinitionActions {
  const writing = useDefinitionWriting();
  const [asked, setAsked] = useState<Asked | null>(null);
  const close = () => setAsked(null);
  return {
    writing,
    ask: setAsked,
    dialogs: (
      <>
        {asked && <AskedForm asked={asked} writing={writing} onClose={close} onJoined={onJoined} />}
        <DeleteQuestion
          about={asked?.what === "delete" ? asked.about : undefined}
          onClose={close}
          onDelete={async (about) => {
            await writing.remove(about);
            close();
            onDeleted?.();
          }}
        />
      </>
    ),
  };
}

/** What can be done with one. What some of its tables would refuse says so. */
export function useDefinitionMenu(writable: boolean, { ask }: DefinitionActions, onEdit: (about: Known) => void) {
  const admin = useAuthStore((s) => s.isAdmin());
  return (about: Known, edits = true): { actions: Action[][]; destructive: Action[] } => {
    const link: Action = { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(thingPath(about.reference))) };
    if (!writable) return { actions: [[link]], destructive: [] };
    const out = admin || !about.hidden ? undefined : `It is also used on ${plural(about.hidden, "table")} you do not have access to. An administrator can do this`;
    const change: (Action | false)[] = [
      edits && { id: "edit", label: "Edit", icon: Pencil, onSelect: () => onEdit(about) },
      isGlossary(about.kind) && { id: "move", label: "Move to another group…", icon: FolderInput, onSelect: () => ask({ what: "move", about }) },
      about.kind === "tag" && { id: "join", label: "Merge with another tag…", icon: Merge, reason: out, onSelect: () => ask({ what: "join", about }) },
    ];
    return {
      actions: [[link], change.filter((a) => a !== false)].filter((group) => group.length > 0),
      destructive: [{ id: "delete", label: "Delete…", icon: Trash2, reason: out, onSelect: () => ask({ what: "delete", about }) }],
    };
  };
}
