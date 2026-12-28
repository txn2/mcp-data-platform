import { Ban, BookOpen, Copy, FolderPlus, Link2, Pencil, Play, Trash2, TriangleAlert, User } from "lucide-react";

import { StarOf } from "@/components/library/StarOf";
import { PageHeader } from "@/components/patterns/PageHeader";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { copyLink } from "@/lib/copyLink";
import { sayCount, sayWhen } from "@/lib/values";
import { HOME } from "../routes";
import { inText, titleOf } from "../words";
import type { One } from "./useOne";
import { asksValues, cannotStart } from "./standing";

function Standing({ row }: Pick<One, "row">) {
  const signs = {
    library: { icon: BookOpen, word: "Library", look: "" },
    off: { icon: Ban, word: "Turned off", look: "text-destructive" },
    outdated: { icon: TriangleAlert, word: "Outdated", look: "text-warn" },
  };
  const sign = signs[row.state as keyof typeof signs];
  if (!sign) return null;
  return <span className={`inline-flex items-center gap-1 ${sign.look}`}><sign.icon aria-hidden className="size-3.5" />{sign.word}</span>;
}

const by = ({ row, nameOf }: One) => (row.owner ? `By ${inText(nameOf(row.owner))}` : "No owner");

function menuOf({ row, can, writes, writer, admin, ask }: One, onSwitch: (on: boolean) => void): Action[][] {
  const link: Action = { id: "link", label: "Copy link", icon: Link2, onSelect: () => copyLink(window.location.href) };
  const change: Action[] = [
    ...(writes ? [{ id: "rename", label: "Rename…", icon: Pencil, onSelect: () => ask("rename") }] : []),
    { id: "project", label: "Add to a project…", icon: FolderPlus, onSelect: () => ask("project") },
  ];
  const copy: Action[] = row.library || !writer ? [] : [{ id: "copy", label: "Make a copy…", icon: Copy, onSelect: () => ask("copy") }];
  const owner: Action[] = admin ? [{ id: "owner", label: row.owner ? "Another owner…" : "Select an owner…", icon: User, onSelect: () => ask("owner") }] : [];
  const off = row.state === "off";
  const turn: Action[] = row.library || row.state === "outdated" ? [] : [off ? { id: "on", label: "Turn on", icon: Play, onSelect: () => onSwitch(true) } : { id: "off", label: "Turn off…", icon: Ban, onSelect: () => ask("off") }];
  return can ? [[link, ...change, ...copy, ...owner], turn] : [[link, ...copy]];
}

function RunButton({ one }: { one: One }) {
  const { row, can, ask } = one;
  if (!can || row.library) return null;
  return <Button type="button" reason={cannotStart(row)} onClick={() => ask("run")}><Play aria-hidden />{asksValues(one) ? "Run…" : "Run now"}</Button>;
}

/** Whose it is, whether it can run, and what can be done with it. */
export function Head({ one, onSwitch }: { one: One; onSwitch: (on: boolean) => void }) {
  const { row, can, base, go, ask } = one;
  return (
    <PageHeader
      backLabel="Automations"
      onBack={() => go(base)}
      title={titleOf(row)}
      marks={base === HOME && <StarOf kind="automation" id={row.id} />}
      subtitle={
        <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
          <Standing row={row} />
          <span className={row.owner ? undefined : "font-medium text-destructive"}>{by(one)}</span>
          <span>Version {sayCount(row.version)}, saved {sayWhen(new Date(row.updated_at))}</span>
        </span>
      }
      actions={
        <>
          <RunButton one={one} />
          <ActionMenu label="More actions for this automation" groups={menuOf(one, onSwitch)} destructive={can ? [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => ask("delete") }] : []} />
        </>
      }
    />
  );
}
