import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { Maximize2 } from "lucide-react";

import { useChat } from "@/api/portal/hooks/chats";
import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { isBeside, placeIn, toChat, toProjectChat } from "@/pages/chat/address";
import { ChatView } from "@/pages/chat/ChatView";
import { TopicFrom, useTopicFrom } from "@/pages/chat/TopicFrom";
import type { PartProps } from "../words";
import { ChatOrTopics } from "./ChatOrTopics";

/** Room for a few messages and the box under them, however low the window is. */
const LOWEST = 380;

/** The height from where a part of the page begins to the bottom of the page. */
function useRestOfPage(part: RefObject<HTMLElement | null>): number {
  const [height, setHeight] = useState(LOWEST);
  const measure = useRef(() => undefined as void);
  measure.current = () => {
    const page = part.current?.closest("main");
    if (!page || !part.current) return;
    const top = part.current.getBoundingClientRect().top - page.getBoundingClientRect().top + page.scrollTop;
    const edge = parseFloat(getComputedStyle(page).paddingBottom) || 0;
    setHeight(Math.max(LOWEST, Math.floor(page.clientHeight - top - edge)));
  };
  // What stands above it can change with every drawing of the page.
  useLayoutEffect(() => measure.current());
  useEffect(() => {
    const page = part.current?.closest("main");
    if (!page) return;
    const sizes = new ResizeObserver(() => measure.current());
    sizes.observe(page);
    return () => sizes.disconnect();
  }, [part]);
  return height;
}

/** The chat of a project, in its Discussions (#3602). */
export function ProjectChatPage({ project, location, onNavigate }: PartProps) {
  const card = useRef<HTMLDivElement>(null);
  const height = useRestOfPage(card);
  const topic = useTopicFrom();
  const { data: chat } = useChat(project.id);
  const place = placeIn(location);
  const alone = toChat(project.id);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <ChatOrTopics project={project} value="chat" onNavigate={onNavigate}>
        <Button asChild variant="ghost" className="max-md:ml-auto"><a href={inBase(alone)} onClick={openHere(() => onNavigate(alone))}><Maximize2 aria-hidden /><span className="max-md:sr-only">Open in Chat</span></a></Button>
      </ChatOrTopics>
      <div ref={card} style={{ height }} className="@container/chat overflow-hidden rounded-xl border bg-card">
        <div className={cn("grid h-full grid-cols-[minmax(0,1fr)] grid-rows-[minmax(0,1fr)]", isBeside(place) && "@min-[816px]/chat:grid-cols-[minmax(0,1fr)_320px]")}>
          <ChatView id={project.id} place={place} base={toProjectChat(project.id)} inProject onTopic={chat?.can.write ? topic.start : undefined} onNavigate={onNavigate} />
        </div>
      </div>
      <TopicFrom project={project.id} {...topic} onNavigate={onNavigate} />
    </div>
  );
}
