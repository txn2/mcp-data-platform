import { useMemo, useState } from "react";
import { SheetButtons } from "../parts";

import { toastWithUndo } from "@/api/changes";
import type { ProjectHeader } from "@/api/portal/hooks/projectHeader";
import { findToAdd, takeBackItems, useAddItems, useItemsRefresh, useToAdd, type Candidate } from "@/api/portal/hooks/projectItems";
import type { ProjectKind } from "@/api/portal/hooks/projects";
import { PickManyField } from "@/components/ui/picker";
import { Loading, Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem, PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { KINDS } from "./things";

const MOST = 200;
const keyOf = (kind: ProjectKind, id: string) => `${kind}:${id}`;
const refOf = (key: string) => ({ kind: key.slice(0, key.indexOf(":")) as ProjectKind, item: key.slice(key.indexOf(":") + 1) });

const itemOf = (c: Candidate, here: ReadonlySet<string>): PickItem => ({
  id: keyOf(c.kind, c.id), name: c.name || "No name", detail: [KINDS[c.kind].one, c.detail].filter(Boolean).join(" · "), group: KINDS[c.kind].many, icon: KINDS[c.kind].icon, reason: here.has(keyOf(c.kind, c.id)) ? "Here already" : undefined,
});

/** What was not added, and why, after the rest was. */
export interface Partly {
  added: number;
  not: { name: string; reason: string }[];
}

const ANY = { title: "Add to this project", label: "What to add", placeholder: "Search sites, tables, assets…", help: "Adding an item does not change who can open it." };
const FILES = { title: "Link files or folders", label: "Which", placeholder: "Search in all of Resources", help: "Nothing is copied. People see a linked item only if they have access to it where it is kept." };
const FILE_KINDS: ProjectKind[] = ["resource", "resource_folder"];

/** Puts things that exist into the project. It gives nobody access to them. */
export function AddSheet({ project, files = false, onClose, onPartly }: { project: ProjectHeader; /** Files and folders of Resources alone. */ files?: boolean; onClose: () => void; onPartly: (p: Partly) => void }) {
  const words = files ? FILES : ANY;
  const start = useToAdd(project.id);
  const admin = useAuthStore((s) => s.isAdmin());
  const [chosen, setChosen] = useState<string[]>([]);
  const [names, setNames] = useState<Record<string, string>>({});
  const [unread, setUnread] = useState<ProjectKind[]>([]);
  const add = useAddItems(project.id);
  const refresh = useItemsRefresh(project.id);

  const source = useMemo((): PickSource => {
    const here = new Set(start.data?.here.map((h) => keyOf(h.kind, h.id)));
    const recent = (start.data?.recent ?? []).filter((r) => !files || FILE_KINDS.includes(r.kind)).map((r) => itemOf({ kind: r.kind, id: r.id, name: r.name }, here));
    return {
      word: ["item", "items"],
      placeholder: words.placeholder,
      recent: recent.map((r) => r.id),
      recentTitle: "Used last",
      search: async (text, signal) => {
        const { found, failed } = await findToAdd(project.id, text, { admin, only: files ? FILE_KINDS : undefined }, signal);
        setUnread(failed);
        const rest = [...found.values()].flatMap((f) => f.items.map((c) => itemOf(c, here)));
        const first = text.trim() ? [] : recent;
        return { items: [...first, ...rest.filter((i) => !first.some((r) => r.id === i.id))], total: [...found.values()].reduce((n, f) => n + f.all, 0) };
      },
      whenEmpty: "There is nothing you could add yet.",
    };
  }, [start.data, project.id, admin, files, words]);

  const send = () => add.mutate(chosen.map(refOf), {
    onSuccess: ({ applied, skipped }) => {
      onClose();
      if (skipped.length) onPartly({ added: applied.length, not: skipped.map((s) => ({ name: names[keyOf(s.kind, s.item)] ?? s.item, reason: s.reason })) });
      toastWithUndo(skipped.length ? `${applied.length} added, ${skipped.length} not` : `${plural(applied.length, "item")} added`, applied.length ? () => takeBackItems(project.id, applied) : undefined, () => void refresh());
    },
  });
  return (
    <Sheet
      open
      title={words.title}
      onClose={onClose}
      dirty={chosen.length > 0}
      busy={add.isPending}
      onSubmit={send}
      failure={add.isError && <Note tone="error" title="Nothing was added">{add.error.message} What you chose is still here.</Note>}
      footer={<SheetButtons busy={add.isPending} doing="Adding…" onClose={onClose}>{chosen.length ? `Add ${plural(chosen.length, "item")}` : "Add"}</SheetButtons>}
    >
      {start.isPending ? <Loading label="Loading what you can add" /> : (
        <>
          <PickManyField label={words.label} required missing="Choose at least one item." help={words.help} max={MOST} source={source} value={chosen} onChange={(next, items) => { setChosen(next); setNames((was) => ({ ...was, ...Object.fromEntries(items.map((i) => [i.id, i.name])) })); }} />
          {unread.length > 0 && <Note tone="warn" title="Not everything is offered">{unread.map((k) => KINDS[k].many).join(", ")} could not be read just now. Search again in a moment.</Note>}
        </>
      )}
    </Sheet>
  );
}
