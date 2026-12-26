import { useState, type ReactNode } from "react";
import { BookOpen, EyeOff, LockKeyhole, SearchX, Trash2, type LucideIcon } from "lucide-react";

import type { PageFacts } from "@/api/portal/hooks/pages";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { DetailPage } from "@/components/ui/detail";
import { Note, Say } from "@/components/ui/say";
import type { Navigate } from "../parts/KnowledgeFrame";
import { messageOf } from "../parts/sending";
import type { Up } from "../parts/ThingPage";
import { askedPath } from "../search/address";
import { PAGES_PATH } from "./address";
import { usePageActions } from "./usePageActions";
import { quoted } from "./words";

const KEPT_DAYS = 30;

function Empty({ icon, title, children, actions, name, up }: { icon: LucideIcon; title: string; children: ReactNode; actions: ReactNode; name: string; up: Up }) {
  return (
    <DetailPage crumbs={[up.home, up]} word="page" name={name}>
      <Card className="px-5 py-0"><Say icon={icon} title={title} actions={actions}>{children}</Say></Card>
    </DetailPage>
  );
}

/** A page that was deleted or hidden, which somebody who writes can bring back from here. */
function Away({ facts, up, onNavigate }: { facts: PageFacts; up: Up; onNavigate: Navigate }) {
  const { restore } = usePageActions();
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const hidden = facts.state === "hidden";
  const title = facts.title ?? "This page";
  const bring = async () => {
    setBusy(true);
    setFailure("");
    try {
      await restore({ id: facts.id ?? "", title }, hidden);
    } catch (error) {
      setFailure(messageOf(error));
      setBusy(false);
    }
  };
  return (
    <Empty
      icon={hidden ? EyeOff : Trash2}
      up={up}
      name={title}
      title={`${quoted(title)} is ${hidden ? "hidden" : "in Trash"}`}
      actions={<>
        {facts.may_edit !== false && <Button type="button" busy={busy && "Bringing it back…"} onClick={() => void bring()}>{hidden ? "Bring it back" : "Restore it"}</Button>}
        <Button type="button" variant="outline" onClick={() => onNavigate(PAGES_PATH)}>Go to the list of pages</Button>
      </>}
    >
      {hidden ? "Nobody finds it in the list or by searching. You can bring it back here." : `Nobody can read it now, and links to it do not work. It is kept for ${KEPT_DAYS} days.`}
      {failure && <Note tone="error" title="It was not brought back." className="mt-2 text-left">{failure}</Note>}
    </Empty>
  );
}

/** Why the page is not shown: it is in Trash, it is hidden, it is closed to this reader, or there is none. */
export function NotHere({ facts, up, onNavigate }: { facts?: PageFacts; up: Up; onNavigate: Navigate }) {
  if (facts?.state === "trash" || facts?.state === "hidden") return <Away facts={facts} up={up} onNavigate={onNavigate} />;
  if (facts?.state === "closed") {
    const vendor = facts.vendor ?? "an API";
    return (
      <Empty icon={LockKeyhole} up={up} name="Page" title="You cannot read this page" actions={<Button type="button" onClick={() => onNavigate(PAGES_PATH)}><BookOpen aria-hidden />See the other pages</Button>}>
        It comes with {vendor}, and only people who can use {vendor} see it. An administrator can change what you can use.
      </Empty>
    );
  }
  return (
    <Empty icon={SearchX} up={up} name="Page" title="There is no page at this address" actions={<><Button type="button" onClick={() => onNavigate(askedPath({ words: "" }))}>Search Knowledge</Button><Button type="button" variant="outline" onClick={() => onNavigate(PAGES_PATH)}>Go to the list of pages</Button></>}>
      It was deleted, or the address is not complete. Look for it by a word that is in it.
    </Empty>
  );
}
