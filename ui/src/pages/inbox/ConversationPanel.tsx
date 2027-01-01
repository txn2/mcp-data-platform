import { SearchX, X } from "lucide-react";

import { ApiError } from "@/api/portal/client";
import { useConversation, useReadIt, type FullConversation } from "@/api/portal/hooks/conversations";
import { useLeave } from "@/components/feedback/draftGuard";
import { SlideOver } from "@/components/feedback/SlideOver";
import { ThreadDetail } from "@/components/feedback/ThreadDetail";
import { IconButton } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { Say } from "@/components/ui/say";
import { topicPath } from "@/lib/discussion";
import { inBase } from "@/lib/inApp";

const PLACES: Record<string, [path: string, noun: string]> = { asset: ["/assets", "asset"], collection: ["/collections", "collection"], prompt: ["/prompts", "prompt"], knowledge_page: ["/knowledge/pages", "page"] };

type About = FullConversation["about"];

/** A topic that is closed is read, and answered once it is open again (#3597). */
const isShut = ({ about, status }: FullConversation) => about.type === "project" && status === "resolved";

/** One conversation beside the Inbox, with everything that can be done in it. */
export function ConversationPanel({ id, onClose, onNavigate }: { id: string; onClose: () => void; onNavigate: (path: string) => void }) {
  const read = useConversation(id);
  useReadIt(read.data);
  const about = read.data?.about;
  const missing = read.error instanceof ApiError && read.error.status === 404;
  return (
    <SlideOver title="Conversation" onClose={onClose}>
      <Top title={titleOf(about, missing)} onClose={onClose}>
        {read.data && <OpenIt about={read.data.about} shut={isShut(read.data)} id={id} onNavigate={onNavigate} />}
      </Top>
      {missing
        ? <Say icon={SearchX} title="Conversation not found" className="px-4">It was deleted, or you do not have access to the item it is about.</Say>
        : <div className="min-h-0 flex-1"><ThreadDetail threadId={id} canModerate={false} readOnly={about?.gone || (read.data && isShut(read.data))} onDeleted={onClose} /></div>}
    </SlideOver>
  );
}

/** The page a conversation is on, and what that page is. */
function placeOf(about: About, id: string): { to: string; noun: string } | null {
  if (!about.id) return null;
  if (about.type === "project") return { to: topicPath(about.id, id), noun: "topic" };
  const place = PLACES[about.type];
  return place ? { to: `${place[0]}/${encodeURIComponent(about.id)}#thread-${id}`, noun: place[1] } : null;
}

/** The way to what it is about, or that it was deleted. */
function OpenIt({ about, shut, id, onNavigate }: { about: About; shut: boolean; id: string; onNavigate: (path: string) => void }) {
  const place = placeOf(about, id);
  if (!place) return null;
  const { to, noun } = place;
  if (about.gone) return <p className="text-soft-foreground">The {noun} was deleted. You can still read the conversation, but not reply.</p>;
  const link = <a href={inBase(to)} onClick={openHere(() => onNavigate(to))} className="inline-flex w-fit items-center text-link underline-offset-2 hover:underline max-md:min-h-11">Open {noun}</a>;
  if (!shut) return link;
  return <><p className="text-soft-foreground">The topic is closed. You can still read the conversation, but not reply.</p>{link}</>;
}

function titleOf(about: About | undefined, missing: boolean): string {
  if (missing || !about) return "Conversation";
  return about.type === "standalone" ? "General" : about.name || "Conversation";
}

function Top({ title, onClose, children }: { title: string; onClose: () => void; children: React.ReactNode }) {
  const leave = useLeave();
  return (
    <div className="flex items-start gap-1.5 border-b py-2.5 pr-3 pl-4">
      <div className="grid min-w-0 flex-1 gap-0.5 pt-1">
        <h2 className="line-clamp-2 text-lg leading-snug font-semibold wrap-anywhere"><bdi>{title}</bdi></h2>
        {children}
      </div>
      <IconButton label="Close" onClick={() => leave(onClose)}><X aria-hidden /></IconButton>
    </div>
  );
}
