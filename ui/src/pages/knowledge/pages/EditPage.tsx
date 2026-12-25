import { useEffect, type ReactNode } from "react";

import { toastWithUndo } from "@/api/changes";
import { readPage, savePage, useOnePage, usePageFacts, usePagesRefresh } from "@/api/portal/hooks/pages";
import type { KnowledgePage } from "@/api/portal/types";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { toPage } from "@/pages/projects/words";
import type { KnowledgePageProps } from "../parts/KnowledgeFrame";
import { loadOf, ThingPage, upTo } from "../parts/ThingPage";
import type { Based } from "../parts/Writing";
import { pagePath, PAGES_PATH } from "./address";
import { NotHere } from "./NotHere";
import { OnlyRead } from "./OnlyRead";
import { PageForm } from "./PageForm";
import { quoted } from "./words";
import { basedOnPage, toWrite, type Written } from "./written";

interface ChangeFormProps {
  page: KnowledgePage;
  /** What it says already when the form opens, if not what is saved. */
  typed?: Written;
  top?: (value: Written) => ReactNode;
  onSaved?: () => void;
  onDone: () => void;
}

/** Changes a page that is there. */
export function ChangeForm({ page, typed, top, onSaved, onDone }: ChangeFormProps) {
  const refresh = usePagesRefresh();
  const send = async (value: Written, was: Based<Written>) => {
    const now = await savePage(page.id, Number(was.versions.page), toWrite(value));
    onSaved?.();
    await refresh();
    toastWithUndo("Saved. Assistants use it from now on", () => savePage(page.id, now.current_version, toWrite(was.value)), () => void refresh());
  };
  return <PageForm page={page.id} title={`Edit ${quoted(page.title)}`} draftKey={`knowledge-page:${page.id}`} start={basedOnPage(page)} typed={typed} top={top} onSend={send} onRead={() => readPage(page.id).then(basedOnPage)} onDone={onDone} />;
}

/** Where the page is changed when that is not here. */
function elsewhere(page: KnowledgePage): string | null {
  if (page.project_id) return toPage(page.project_id, page.id, true);
  return page.builtin || page.vendor_catalog ? pagePath(page.id) : null;
}

/** Changes a page of Knowledge, at an address of its own (#3337). */
export function EditPage({ id, onNavigate }: KnowledgePageProps & { id: string }) {
  const writes = usePortalAccess().knowledge === "write";
  const { data: page, error, refetch } = useOnePage(id);
  const facts = usePageFacts(id);
  const done = () => onNavigate(pagePath(id), { replace: true });
  const up = upTo(onNavigate, "Pages", PAGES_PATH);
  const there = page ? elsewhere(page) : null;
  useEffect(() => {
    if (there) onNavigate(there, { replace: true });
  }, [there, onNavigate]);
  if (!writes) return <OnlyRead up={up} onNavigate={onNavigate} />;
  const load = loadOf(Boolean(page), error);
  if (load === "gone" && !facts.isPending) return <NotHere facts={facts.data} up={up} onNavigate={onNavigate} />;
  if (!page || there) return <ThingPage up={up} word="page" name="" load={load === "failed" ? "failed" : "loading"} onAgain={() => void refetch()} gone={{ text: "", go: "" }} />;
  return <ThingPage up={up} word="page" name={`Edit ${quoted(page.title)}`} onAgain={() => undefined} gone={{ text: "", go: "" }} first={<ChangeForm page={page} onDone={done} />} />;
}
