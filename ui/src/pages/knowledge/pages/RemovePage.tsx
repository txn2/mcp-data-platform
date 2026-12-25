import { useKnowledgeBacklinks } from "@/api/portal/hooks/knowledge-pages";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { refOf } from "@/lib/refScheme";
import { plural } from "@/lib/values";
import { orSay } from "../parts/sending";
import { usePageActions } from "./usePageActions";
import { quoted } from "./words";

const KEPT = "It stays in Trash for 30 days, and can be restored from there.";

export interface RemovedPage {
  id: string;
  title: string;
  from: string;
  vendor?: string;
}

const isOurs = (page: RemovedPage) => page.from === "here" || page.from === "project";

function WhatIsLost({ page }: { page: RemovedPage }) {
  const links = useKnowledgeBacklinks(refOf("knowledge_page", page.id)).data?.pages.length ?? 0;
  if (!isOurs(page)) {
    return (
      <>
        <p>The page no longer appears in the list or in search, and assistants stop using it.</p>
        <p>{page.from === "builtin" ? "To bring it back, open the list of pages, then ⋯, Bring back built-in pages." : `New versions${page.vendor ? ` from ${page.vendor}` : ""} do not bring it back. You can, from this page or from Trash.`}</p>
      </>
    );
  }
  return (
    <>
      <p>The page is no longer available to people or assistants.{links > 0 && ` ${plural(links, "page")} ${links === 1 ? "mentions" : "mention"} it, and ${links === 1 ? "its link" : "their links"} will not work.`}</p>
      <p>{KEPT}</p>
    </>
  );
}

/** Asks before a page is deleted, or before one that comes with the portal is hidden. */
export function RemovePage({ page, onClose, onDone }: { page: RemovedPage; onClose: () => void; onDone?: () => void }) {
  const { remove } = usePageActions();
  const hides = !isOurs(page);
  const go = async () => {
    await orSay(`The page was not ${hides ? "hidden" : "deleted"}`, () => remove(page, hides));
    onClose();
    onDone?.();
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`${hides ? "Hide" : "Delete"} ${quoted(page.title)}?`}
      description={<WhatIsLost page={page} />}
      confirmLabel={hides ? "Hide it for everyone" : "Delete the page"}
      busyLabel={hides ? "Hiding…" : "Deleting…"}
      cancelLabel="Keep it"
      destructive={!hides}
      onConfirm={go}
    />
  );
}
