import { useState } from "react";
import { SheetButtons } from "../parts";

import { toastWithUndo, undoChange } from "@/api/changes";
import { takeBackItems, useAddItems, useTakeOut } from "@/api/portal/hooks/projectItems";
import { deletePage, makePage, useChangePages, usePagesRefresh, type PageList, type PageRow } from "@/api/portal/hooks/projectPages";
import { RadioField } from "@/components/ui/choice-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { under as allUnder, type TreeNode } from "@/lib/treeOrder";
import { plural } from "@/lib/values";
import { AskSheet } from "../frame/AskSheet";
import { asPlace, fromPlace, knowledgeSource, PAGE_TITLE_MAX, placeSource, short, WHO_READS } from "./pageWords";

/** A new page of the project, which opens to be written. */
export function NewPageSheet({ project, nodes, under, onClose, onMade }: { project: string; nodes: TreeNode[]; under: string; onClose: () => void; onMade: (id: string) => void }) {
  const [title, setTitle] = useState("");
  const [place, setPlace] = useState<string | null>(asPlace(under));
  const make = useChangePages(project, () => makePage(project, { title: title.trim(), under: fromPlace(place) }));
  return (
    <Sheet
      open
      kind="small"
      title="New page"
      onClose={onClose}
      dirty={title !== ""}
      busy={make.isPending}
      onSubmit={() => make.mutate(undefined, { onSuccess: (p) => onMade(p.id) })}
      failure={make.isError && <Note tone="error" title="It was not created">{make.error.message} What you typed is still here.</Note>}
      footer={<SheetButtons busy={make.isPending} doing="Creating…" onClose={onClose}>Create and write</SheetButtons>}
    >
      <p>{WHO_READS}</p>
      <TextField label="Title" required missing="Give the page a title." max={PAGE_TITLE_MAX} example="What we promised the landlord" value={title} onChange={setTitle} />
      <PickOneField label="Under" required missing="Choose where it stands." source={placeSource(nodes)} value={place} onChange={setPlace} />
    </Sheet>
  );
}

/** Pages others keep, shown in this project too. */
export function LinkPagesSheet({ project, list, onClose, onAdded }: { project: string; list: PageList; onClose: () => void; onAdded: (id: string) => void }) {
  const [pages, setPages] = useState<string[]>([]);
  const [source] = useState(() => knowledgeSource(new Set([...list.own, ...list.linked].map((p) => p.id))));
  const add = useAddItems(project);
  const refresh = usePagesRefresh(project);
  const send = () => add.mutate(pages.map((item) => ({ kind: "knowledge_page", item })), {
    onSuccess: async ({ applied, skipped }) => {
      await refresh();
      if (applied.length === 0) return;
      onAdded(applied[0]!.item);
      toastWithUndo(`${plural(applied.length, "page")} added${skipped.length ? `. ${plural(skipped.length, "was", "were")} not: ${skipped[0]!.reason}` : ""}`, () => takeBackItems(project, applied), () => void refresh(), "Taken out again");
    },
  });
  const none = add.data && add.data.applied.length === 0;
  return (
    <Sheet
      open
      title="Add pages from the rest of Knowledge"
      onClose={onClose}
      dirty={pages.length > 0}
      busy={add.isPending}
      onSubmit={send}
      failure={(add.isError || none) && <Note tone="error" title="They were not added">{add.error?.message ?? add.data?.skipped[0]?.reason}</Note>}
      footer={<SheetButtons busy={add.isPending} doing="Adding…" onClose={onClose}>{pages.length ? `Add ${plural(pages.length, "page")}` : "Add"}</SheetButtons>}
    >
      <p>The pages stay in Knowledge, and their current editors keep maintaining them. It does not give anyone access.</p>
      <PickManyField label="Pages" required missing="Choose at least one page." source={source} value={pages} onChange={setPages} />
    </Sheet>
  );
}

/** Asks before a page goes, and what becomes of the ones under it. */
export function DeletePageSheet({ project, page, nodes, onClose, onGone }: { project: string; page: PageRow; nodes: TreeNode[]; onClose: () => void; onGone: () => void }) {
  const below = allUnder(nodes, page.id).length;
  const [how, setHow] = useState<"up" | "too">("up");
  const refresh = usePagesRefresh(project);
  const gone = useChangePages(project, () => deletePage(project, page.id, how === "too"));
  const go = () => gone.mutate(undefined, {
    onSuccess: ({ pages, undo }) => {
      onGone();
      toastWithUndo(pages > 1 ? `${plural(pages, "page")} deleted` : `“${short(page.title)}” deleted`, undo && (() => undoChange(undo)), () => void refresh(), pages > 1 ? "The pages are back" : "The page is back");
    },
  });
  return (
    <AskSheet title={`Delete “${short(page.title)}”?`} danger act={how === "too" && below ? `Delete ${plural(below + 1, "page")}` : "Delete the page"} busy={gone.isPending && "Deleting…"} failure={gone.error && `It was not deleted. ${gone.error.message}`} onClose={onClose} onAct={go}>
      <p>Everyone in the project loses it, and links to it stop working.</p>
      {below > 0 && (
        <RadioField
          label={below === 1 ? "The page under it" : `The ${below} pages under it`}
          value={how}
          onChange={setHow}
          options={[{ value: "up", label: below === 1 ? "Moves one level up" : "Move one level up" }, { value: "too", label: below === 1 ? "Is deleted too" : "Are deleted too" }]}
        />
      )}
    </AskSheet>
  );
}

/** Asks before a page kept elsewhere leaves the project. */
export function TakePageOutSheet({ project, page, onClose, onOut }: { project: string; page: PageRow; onClose: () => void; onOut: () => void }) {
  const out = useTakeOut(project);
  const refresh = usePagesRefresh(project);
  const go = () => out.mutate({ kind: "knowledge_page", item: page.id }, {
    onSuccess: async ({ undo }) => {
      await refresh();
      onOut();
      toastWithUndo("Taken out of this project", undo && (() => undoChange(undo)), () => void refresh(), "It is back in the project");
    },
  });
  return (
    <AskSheet title={`Take “${short(page.title)}” out of this project?`} act="Take it out" busy={out.isPending && "Taking it out…"} failure={out.error && `It is still here. ${out.error.message}`} onClose={onClose} onAct={go}>
      <p>It stays in Knowledge, and nobody loses access to it. Assistants no longer find it in this project.</p>
    </AskSheet>
  );
}
