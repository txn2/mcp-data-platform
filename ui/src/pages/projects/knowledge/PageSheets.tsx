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
      failure={make.isError && <Note tone="error" title="The page could not be created">{make.error.message} Your entries are kept.</Note>}
      footer={<SheetButtons busy={make.isPending} doing="Creating…" onClose={onClose}>Create page</SheetButtons>}
    >
      <p>{WHO_READS}</p>
      <TextField label="Title" required missing="Enter a title." max={PAGE_TITLE_MAX} example="Lease terms" value={title} onChange={setTitle} />
      <PickOneField label="Parent page" required missing="Select a parent page." source={placeSource(nodes)} value={place} onChange={setPlace} />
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
      toastWithUndo(`${plural(applied.length, "page")} added${skipped.length ? `. ${plural(skipped.length, "page", "pages")} could not be added: ${skipped[0]!.reason}` : ""}`, () => takeBackItems(project, applied), () => void refresh(), "Pages removed");
    },
  });
  const none = add.data && add.data.applied.length === 0;
  return (
    <Sheet
      open
      title="Add pages from Knowledge"
      onClose={onClose}
      dirty={pages.length > 0}
      busy={add.isPending}
      onSubmit={send}
      failure={(add.isError || none) && <Note tone="error" title="The pages could not be added">{add.error?.message ?? add.data?.skipped[0]?.reason}</Note>}
      footer={<SheetButtons busy={add.isPending} doing="Adding…" onClose={onClose}>{pages.length ? `Add ${plural(pages.length, "page")}` : "Add"}</SheetButtons>}
    >
      <p>The pages stay in Knowledge and are still maintained there. Adding them does not give anyone access.</p>
      <PickManyField label="Pages" required missing="Select at least one page." source={source} value={pages} onChange={setPages} />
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
      toastWithUndo(pages > 1 ? `${plural(pages, "page")} deleted` : `“${short(page.title)}” deleted`, undo && (() => undoChange(undo)), () => void refresh(), pages > 1 ? "Pages restored" : "Page restored");
    },
  });
  return (
    <AskSheet title={`Delete “${short(page.title)}”?`} danger act={how === "too" && below ? `Delete ${plural(below + 1, "page")}` : "Delete page"} busy={gone.isPending && "Deleting…"} failure={gone.error && `The page could not be deleted. ${gone.error.message}`} onClose={onClose} onAct={go}>
      <p>It is deleted for everyone in the project, and links to it stop working.</p>
      {below > 0 && (
        <RadioField
          label={below === 1 ? "The sub-page" : `The ${below} sub-pages`}
          value={how}
          onChange={setHow}
          options={[{ value: "up", label: below === 1 ? "Is moved one level up" : "Are moved one level up" }, { value: "too", label: below === 1 ? "Is also deleted" : "Are also deleted" }]}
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
      toastWithUndo("Page removed from this project", undo && (() => undoChange(undo)), () => void refresh(), "Page added to the project again");
    },
  });
  return (
    <AskSheet title={`Remove “${short(page.title)}” from this project?`} act="Remove" busy={out.isPending && "Removing…"} failure={out.error && `The page could not be removed. ${out.error.message}`} onClose={onClose} onAct={go}>
      <p>The page stays in Knowledge, and access to it does not change. Assistants no longer find it in this project.</p>
    </AskSheet>
  );
}
