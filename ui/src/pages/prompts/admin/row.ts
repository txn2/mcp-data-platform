import { Archive, CircleCheck, Eye, EyeOff, Filter, Folder, MessageSquare, Pencil, Repeat, RotateCcw, Trash2, User, Users } from "lucide-react";

import type { PromptRow } from "@/api/prompts/types";
import type { Action } from "@/components/ui/action-menu";
import type { ListRow } from "@/components/ui/list";
import { inBase } from "@/lib/inApp";
import { sayWhen } from "@/lib/values";
import type { Naming } from "../list/columns";
import { sayRuns } from "../list/promptRow";
import { quoted, titleOf, toEdit, toPrompt, type Navigate, titlesIn } from "../parts/words";
import type { Change } from "./useBulk";
import { sayPeople, sayRequest, sayStanding } from "./words";

/** What opens for one prompt or several. */
export type Sheet = "owner" | "people" | "move" | "replace" | "delete" | "approve" | "again";

export interface Around extends Naming {
  used: boolean;
  /** The list holds requests, and a row opens what is asked. */
  requests: boolean;
  onNavigate: Navigate;
  onRead: (p: PromptRow) => void;
  onSheet: (what: Sheet, p: PromptRow) => void;
  onNow: (change: Change) => void;
}

/** Turning it on or off, and how it stands. Each can be undone. */
function standing(p: PromptRow, { onNow, onSheet }: Around): Action[] {
  const one = (action: Change["action"], label: string, icon: Action["icon"], did: string, said: string): Action => ({ id: action, label, icon, onSelect: () => onNow({ action, rows: [p], did, said: () => said }) });
  const name = quoted(titleOf(p));
  const library = p.scope !== "personal";
  return [
    ...(p.status === "approved" ? [one("outdated", "Mark as outdated", Archive, "marked as outdated", `${name} is outdated now${library ? " and has left the library" : ""}`)] : []),
    ...(p.status === "deprecated" || p.status === "superseded" ? [{ id: "again", label: "Use it again…", icon: RotateCcw, onSelect: () => onSheet("again", p) } satisfies Action] : []),
    p.enabled ? one("off", "Turn off", EyeOff, "turned off", `${name} is turned off. Nobody can run it now.`) : one("on", "Turn on", Eye, "turned on", `${name} can be run again`),
  ];
}

function actionsOf(p: PromptRow, around: Around): Action[][] {
  const { onNavigate, onRead, onSheet } = around;
  const read: Action[] = p.request ? [{ id: "read", label: "Read the request", icon: MessageSquare, onSelect: () => onRead(p) }] : [];
  if (p.system) return [read];
  return [
    read,
    [
      { id: "edit", label: "Edit…", icon: Pencil, onSelect: () => onNavigate(toEdit(p.id, "/admin/prompts")) },
      { id: "owner", label: "Change the owner…", icon: User, onSelect: () => onSheet("owner", p) },
      { id: "people", label: "Change who can use it…", icon: Users, onSelect: () => onSheet("people", p) },
      { id: "move", label: "Move to a collection…", icon: Folder, onSelect: () => onSheet("move", p) },
    ],
    [
      ...(p.status === "draft" && !p.request ? [{ id: "approve", label: "Approve…", icon: CircleCheck, onSelect: () => onSheet("approve", p) } satisfies Action] : []),
      ...(p.status === "superseded" ? [] : [{ id: "replace", label: "Replace with another prompt…", icon: Repeat, onSelect: () => onSheet("replace", p) } satisfies Action]),
      ...standing(p, around),
    ],
  ];
}

const gone = (p: PromptRow, name: string) => (p.owner_left ? `${name}, no longer here` : name);

/** The facts of a prompt on a phone. */
function lineOf(p: PromptRow, { requests, used, ownerOf, personaOf }: Around): string[] {
  if (requests && p.request) return [sayRequest(p.request, titlesIn(p, personaOf)), gone(p, ownerOf(p)), sayWhen(new Date(p.request.asked_at))];
  return [gone(p, ownerOf(p)), sayPeople(p, personaOf), sayStanding(p), ...(used ? [sayRuns(p)] : [])];
}

/** One prompt in the list of administrators. */
export function adminRow(p: PromptRow, around: Around): ListRow {
  const at = toPrompt(p.id, "/admin/prompts");
  return {
    id: p.id, name: titleOf(p), href: inBase(at), onOpen: () => (around.requests ? around.onRead(p) : around.onNavigate(at)),
    line: lineOf(p, around),
    only: p.system ? undefined : [{ filter: "owner", value: p.owner.toLowerCase(), label: p.mine ? "Only yours" : `Everything of ${around.ownerOf(p)}`, icon: Filter }],
    actions: actionsOf(p, around).filter((group) => group.length > 0),
    destructive: p.system ? undefined : [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => around.onSheet("delete", p) }],
  };
}
