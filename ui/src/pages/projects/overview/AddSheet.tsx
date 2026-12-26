import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { SheetButtons } from "../parts";

import { toastWithUndo } from "@/api/changes";
import type { ProjectHeader } from "@/api/portal/hooks/projectHeader";
import { takeBackItems, toAddQuery, useAddItems, useItemsRefresh, useToAdd } from "@/api/portal/hooks/projectItems";
import type { ProjectKind } from "@/api/portal/hooks/projects";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { keyOf, sayMissing, searchToAdd, type Missing } from "./toAdd";

const MOST = 200;
const refOf = (key: string) => ({ kind: key.slice(0, key.indexOf(":")) as ProjectKind, item: key.slice(key.indexOf(":") + 1) });

/** What was not added, and why, after the rest was. */
export interface Partly {
  added: number;
  not: { name: string; reason: string }[];
}

const ANY = { title: "Add to this project", label: "Items", placeholder: "Search sites, tables, assets…", help: "Adding an item does not change who has access to it." };
const FILES = { title: "Link files or folders", label: "Files or folders", placeholder: "Search Resources", help: "Files are linked, not copied. Team members see a linked item only if they have access to it." };
const FILE_KINDS: ProjectKind[] = ["resource", "resource_folder"];

/** Puts things that exist into the project. It gives nobody access to them. */
export function AddSheet({ project, files = false, onClose, onPartly }: { project: ProjectHeader; /** Files and folders of Resources alone. */ files?: boolean; onClose: () => void; onPartly: (p: Partly) => void }) {
  const words = files ? FILES : ANY;
  const start = useToAdd(project.id);
  const qc = useQueryClient();
  const admin = useAuthStore((s) => s.isAdmin());
  const [chosen, setChosen] = useState<string[]>([]);
  const [names, setNames] = useState<Record<string, string>>({});
  const [missing, setMissing] = useState<Missing>({ waiting: [], failed: [] });
  const add = useAddItems(project.id);
  const refresh = useItemsRefresh(project.id);

  const source: PickSource = {
    word: ["item", "items"],
    placeholder: words.placeholder,
    recent: start.data?.recent.map((r) => keyOf(r.kind, r.id)),
    recentTitle: "Recently used",
    grouped: true,
    hint: sayMissing(missing),
    search: searchToAdd({ project: project.id, admin, only: files ? FILE_KINDS : undefined, start: () => qc.ensureQueryData(toAddQuery(project.id)), onMissing: setMissing }),
    whenEmpty: "There is nothing to add yet.",
  };

  const send = () => add.mutate(chosen.map(refOf), {
    onSuccess: ({ applied, skipped }) => {
      onClose();
      if (skipped.length) onPartly({ added: applied.length, not: skipped.map((s) => ({ name: names[keyOf(s.kind, s.item)] ?? s.item, reason: s.reason })) });
      toastWithUndo(skipped.length ? `${applied.length} added, ${skipped.length} skipped` : `${plural(applied.length, "item")} added`, applied.length ? () => takeBackItems(project.id, applied) : undefined, () => void refresh());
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
      failure={add.isError && <Note tone="error" title="The items could not be added">{add.error.message} Your selection is kept.</Note>}
      footer={<SheetButtons busy={add.isPending} doing="Adding…" onClose={onClose}>{chosen.length ? `Add ${plural(chosen.length, "item")}` : "Add"}</SheetButtons>}
    >
      <PickManyField label={words.label} required missing="Choose at least one item." help={words.help} max={MOST} source={source} value={chosen} onChange={(next, items) => { setChosen(next); setNames((was) => ({ ...was, ...Object.fromEntries(items.map((i) => [i.id, i.name])) })); }} />
    </Sheet>
  );
}
