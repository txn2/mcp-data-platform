import { useEffect, useRef, useState } from "react";

import { toastWithUndo } from "@/api/changes";
import { useNames } from "@/api/portal/hooks/names";
import { alikeOf, createPage, deletePage, readPage, usePagesRefresh, type AlikeCandidate } from "@/api/portal/hooks/pages";
import type { KnowledgePage } from "@/api/portal/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { dropDraft } from "@/lib/drafts";
import { plural } from "@/lib/values";
import type { KnowledgePageProps } from "../parts/KnowledgeFrame";
import { messageOf } from "../parts/sending";
import { ThingPage, upTo } from "../parts/ThingPage";
import type { Based } from "../parts/Writing";
import { pagePath, PAGES_PATH } from "./address";
import { ChangeForm } from "./EditPage";
import { NewTabLink } from "./NewTabLink";
import { OnlyRead } from "./OnlyRead";
import { PageForm } from "./PageForm";
import { quoted } from "./words";
import { added, toWrite, type Written } from "./written";

const DRAFT = "knowledge-page:new";
const LOST_OF = 200;

const empty = (title: string): Based<Written> => ({ value: { text: "", title, summary: "", tags: [], note: "" }, versions: {} });

interface AlikeProps {
  pages: AlikeCandidate[];
  onAdd: (page: AlikeCandidate) => Promise<void>;
  onAllTheSame: () => void;
  onGoOn: () => void;
}

/** Who changed it last, and why nothing can be added to it. */
function AlikeFacts({ page: { builtin, updated_by: by, updated_at: at, can_change: can }, name = by }: { page: AlikeCandidate; name?: string }) {
  return (
    <span className="block text-muted-foreground">
      {builtin ? "It comes with the portal, and cannot be changed" : <>{name ? <><bdi>{name}</bdi> changed it</> : "Changed"} <When at={at} />{!can && ". You can only read it"}</>}
    </span>
  );
}

/** The new page is nearly one that is there. Whoever writes it decides which it becomes. */
function Alike({ pages, onAdd, onAllTheSame, onGoOn }: AlikeProps) {
  const [busy, setBusy] = useState("");
  const names = useNames(pages.map((p) => p.updated_by));
  const [failure, setFailure] = useState("");
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    box.current?.focus();
  }, []);
  const add = async (page: AlikeCandidate) => {
    setBusy(page.id);
    setFailure("");
    try {
      await onAdd(page);
    } catch (error) {
      setFailure(messageOf(error));
      setBusy("");
    }
  };
  return (
    <div ref={box} role="alert" tabIndex={-1} className="scroll-mt-20 outline-none">
      <Note tone="warn" title={`${pages.length === 1 ? "A page says" : `${plural(pages.length, "page")} say`} nearly the same. Yours is not created yet.`}>
        <p>One page about a subject is easier to keep right than two.</p>
        <ul aria-label="Pages that say nearly the same" className="my-1 divide-y">
          {pages.map((p) => (
            <li key={p.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 py-1.5">
              <span className="min-w-0 flex-1 max-md:basis-full"><NewTabLink to={pagePath(p.id)}>{p.title}</NewTabLink><AlikeFacts page={p} name={names[p.updated_by?.toLowerCase() ?? ""]} /></span>
              {p.can_change && <Button type="button" variant="outline" busy={busy === p.id && "Reading it…"} aria-label={`Add mine to it: ${quoted(p.title)}`} onClick={() => void add(p)}>Add mine to it</Button>}
            </li>
          ))}
        </ul>
        {failure && <p className="text-destructive">The page could not be read. {failure} Your text is still here.</p>}
        <div className="flex flex-wrap gap-2">
          <Button type="submit" variant="outline" onClick={onAllTheSame}>Create mine all the same</Button>
          <Button type="button" variant="link" onClick={onGoOn}>Go on writing</Button>
        </div>
      </Note>
    </div>
  );
}

/** What was typed goes on at the end of another page, or back to a page of its own. */
function AddedNote({ into, start, value, onBack }: { into: string; start: Written; value: Written; onBack: () => void }) {
  const [asking, setAsking] = useState(false);
  const touched = JSON.stringify(start) !== JSON.stringify(value);
  return (
    <>
      <Note title={`Your text stands at the end of ${quoted(into)}, with your summary above it.`}>
        <p>Put it where it belongs, then save.</p>
        <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => (touched ? setAsking(true) : onBack())}>Take it back to a page of its own</Button>
      </Note>
      {asking && <ConfirmDialog open onOpenChange={() => setAsking(false)} title="Take it back to a page of its own?" description={<p>Your page is as it was before you added it here. What you changed since is lost.</p>} confirmLabel="Take it back" cancelLabel="Go on here" destructive onConfirm={onBack} />}
    </>
  );
}

const titleIn = (path: string) => (new URLSearchParams(/\?[^#]*/.exec(path)?.[0]).get("title") ?? "").slice(0, LOST_OF);

/** Writes a new page of Knowledge (#3337). */
export function NewPage({ currentPath, onNavigate }: KnowledgePageProps) {
  const writes = usePortalAccess().knowledge === "write";
  const refresh = usePagesRefresh();
  const [alike, setAlike] = useState<{ pages: AlikeCandidate[]; mine: Written } | null>(null);
  const [into, setInto] = useState<{ page: KnowledgePage; mine: Written } | null>(null);
  const [typed, setTyped] = useState<Written>();
  const force = useRef(false);
  const made = useRef("");
  const list = () => onNavigate(PAGES_PATH);
  const up = upTo(onNavigate, "Pages", PAGES_PATH);

  if (!writes) return <OnlyRead up={up} onNavigate={onNavigate} />;

  if (into) {
    const start = added(into.page, into.mine);
    const back = () => {
      setTyped(into.mine);
      setInto(null);
    };
    return (
      <ThingPage up={up} word="page" name={`Edit ${quoted(into.page.title)}`} onAgain={() => undefined} gone={{ text: "", go: "" }}
        first={<ChangeForm page={into.page} typed={start} top={(v) => <AddedNote into={into.page.title} start={start} value={v} onBack={back} />} onSaved={() => dropDraft(DRAFT)} onDone={() => onNavigate(pagePath(into.page.id), { replace: true })} />}
      />
    );
  }

  const send = async (value: Written) => {
    const sure = force.current;
    force.current = false;
    const page = await createPage(toWrite(value), sure);
    made.current = page.id;
    void refresh();
    toastWithUndo("The page is created. Assistants use it from now on", () => deletePage(page.id), () => void refresh(), "The page is in Trash");
  };
  const refused = (error: unknown, mine: Written) => {
    const pages = alikeOf(error);
    if (pages.length) setAlike({ pages, mine });
    return pages.length > 0;
  };
  return (
    <ThingPage up={up} word="page" name="New page" onAgain={() => undefined} gone={{ text: "", go: "" }}
      first={(
        <PageForm
          title="New page"
          draftKey={DRAFT}
          start={empty(titleIn(currentPath))}
          typed={typed}
          fresh
          save="Create the page"
          onSend={send}
          onRefused={refused}
          onDone={() => (made.current ? onNavigate(pagePath(made.current), { replace: true }) : list())}
          top={(value) => alike && (
            <Alike
              pages={alike.pages}
              onAdd={async ({ id }) => {
                const page = await readPage(id);
                setAlike(null);
                setInto({ page, mine: value });
              }}
              onAllTheSame={() => { force.current = true; }}
              onGoOn={() => setAlike(null)}
            />
          )}
        />
      )}
    />
  );
}
