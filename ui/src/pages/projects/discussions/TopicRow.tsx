import { MessageSquare, Paperclip } from "lucide-react";

import type { SaidBy, Topic } from "@/api/portal/hooks/projectTopics";
import { nameIn } from "@/components/discussion/CommentCard";
import { openHere } from "@/components/ui/list-name";
import { PersonPicture } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { plural, sayCount, sayMomentInFull, sayWhen } from "@/lib/values";
import { TopicMarks, TopicTag } from "./TopicMarks";

interface RowProps {
  topic: Topic;
  names: Record<string, string>;
  /** Where it opens, inside the portal. */
  to: string;
  onOpen: () => void;
}

/** One topic of the list: what it is about, how it stands, and the last thing that was said. */
export function TopicRow({ topic: t, names, to, onOpen }: RowProps) {
  const link = "group grid grid-cols-[auto_minmax(0,1fr)] items-start gap-x-3 px-3.5 py-3 outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset md:grid-cols-[auto_minmax(0,1fr)_11rem_6rem]";
  return (
    <li className="border-b first:rounded-t-xl last:rounded-b-xl last:border-b-0">
      <a href={inBase(to)} onClick={openHere(onOpen)} className={link}>
        <PersonPicture size="large" name={names[t.started.email.toLowerCase()]} email={t.started.email} className="mt-0.5" />
        <span className="grid min-w-0 gap-0.5">
          <span className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
            <span className={`min-w-0 wrap-anywhere group-hover:text-link group-hover:underline ${t.new ? "font-semibold" : "font-medium"}`}>{t.title}</span>
            <TopicMarks topic={t} />
          </span>
          <span className="line-clamp-2 wrap-anywhere text-soft-foreground md:line-clamp-1">{t.excerpt}</span>
          <span className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1 text-xs text-muted-foreground">
            <span>Started by <bdi>{nameIn(names, t.started.email)}</bdi>{t.started.assistant && " with an assistant"}, <At at={t.started.at} /></span>
            {t.tags.map((tag) => <TopicTag key={tag}>{tag}</TopicTag>)}
          </span>
          <span className="flex flex-wrap items-center gap-x-3 text-xs text-muted-foreground md:hidden">
            {t.last ? <span><LastBy last={t.last} names={names} />, <At at={t.last.at} /></span> : <span>No replies yet</span>}
            <Numbers topic={t} />
          </span>
        </span>
        <span className="grid min-w-0 gap-0.5 text-xs text-muted-foreground max-md:hidden">
          {t.last ? <><LastBy last={t.last} names={names} /><At at={t.last.at} /></> : "No replies yet"}
        </span>
        <span className="flex justify-end gap-3 text-xs text-muted-foreground max-md:hidden"><Numbers topic={t} /></span>
      </a>
    </li>
  );
}

const At = ({ at }: { at: string }) => <time dateTime={at} title={sayMomentInFull(new Date(at))} className="whitespace-nowrap">{sayWhen(new Date(at))}</time>;

const LastBy = ({ last, names }: { last: SaidBy; names: Record<string, string> }) => <span className="truncate"><bdi className="text-soft-foreground">{nameIn(names, last.email)}</bdi> replied</span>;

/** How many replies and files, as signs with a number. */
function Numbers({ topic: t }: { topic: Topic }) {
  return (
    <>
      {t.files > 0 && <span className="inline-flex items-center gap-1" title={plural(t.files, "file")}><Paperclip aria-hidden className="size-3.5" />{sayCount(t.files)}<span className="sr-only"> {t.files === 1 ? "file" : "files"}</span></span>}
      {t.replies > 0 && <span className="inline-flex items-center gap-1" title={plural(t.replies, "reply", "replies")}><MessageSquare aria-hidden className="size-3.5" />{sayCount(t.replies)}<span className="sr-only"> {t.replies === 1 ? "reply" : "replies"}</span></span>}
    </>
  );
}
