import { BookOpen, Folder, LayoutGrid, MessageSquareText, MessagesSquare, TriangleAlert, type LucideIcon } from "lucide-react";

import type { Conversation } from "@/api/portal/hooks/conversations";
import { useNames } from "@/api/portal/hooks/names";
import { KIND_LABEL, STATUS_TONE, statusWord, THREAD_KINDS } from "@/components/feedback/meta";
import { MessageText } from "@/components/ui/discussion";
import { Status } from "@/components/ui/status";
import { withoutMarks } from "@/lib/discussion";
import { scanMentions } from "@/lib/mentions";
import { plural } from "@/lib/values";
import { StreamRow, StreamRows } from "./Stream";

const ABOUT: Record<string, LucideIcon> = { asset: LayoutGrid, collection: Folder, prompt: MessageSquareText, knowledge_page: BookOpen, project: MessagesSquare };
const iconOf = (c: Conversation) => ABOUT[c.about.type] ?? THREAD_KINDS.find((k) => k.value === c.kind)?.icon ?? MessageSquareText;

/** A rating without words has only its stars to show. */
const saidOf = (c: Conversation) => c.excerpt || (c.rating ? `${plural(c.rating, "star")} of 5` : KIND_LABEL[c.kind]);

/** Conversations, the one with the newest message first. Each opens beside the list. */
export function ConversationList({ label, rows, find, hrefOf, onOpen }: { label: string; rows: Conversation[]; /** Typed words, marked in what was said. */ find: string; hrefOf: (id: string) => string; onOpen: (id: string) => void }) {
  const names = useNames(rows.flatMap((c) => [c.author_email, ...scanMentions(c.excerpt ?? "").map((m) => m.email)]));
  return (
    <StreamRows label={label}>
      {rows.map((c) => {
        const said = <MessageText text={withoutMarks(saidOf(c))} names={names} find={find} />;
        const general = c.about.type === "standalone";
        return (
          <StreamRow
            key={c.id}
            icon={iconOf(c)}
            fresh={c.new}
            freshWord="New"
            title={general ? said : <bdi>{c.about.name || "Deleted item"}</bdi>}
            at={c.last_at}
            text={general ? undefined : said}
            facts={<Facts c={c} name={names[c.author_email.toLowerCase()] ?? c.author_email} />}
            href={hrefOf(c.id)}
            onOpen={() => onOpen(c.id)}
          />
        );
      })}
    </StreamRows>
  );
}

const Dot = () => <span aria-hidden>·</span>;

function Facts({ c, name }: { c: Conversation; name: string }) {
  return (
    <>
      <span>{c.about.type === "project" ? "Topic" : KIND_LABEL[c.kind]} by <bdi>{name}</bdi></span>
      {c.answers > 0 && <><Dot /><span>{plural(c.answers, "answer")}</span></>}
      <Dot />
      <Status word={statusWord(c.about.type, c.status)} tone={STATUS_TONE[c.status]} />
      {c.must_close && <><Dot /><span className="inline-flex items-center gap-1 text-warn"><TriangleAlert aria-hidden className="size-3.5" />Resolution required</span></>}
      {c.about.gone && <><Dot /><span>Deleted</span></>}
    </>
  );
}
