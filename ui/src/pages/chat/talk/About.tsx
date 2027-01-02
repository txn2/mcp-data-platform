import type { ReactNode } from "react";
import { FolderKanban, SquareCheck } from "lucide-react";

import type { AlertLevel, ChatAbout, ChatPerson } from "@/api/portal/chatTypes";
import { useAboutChat, useAlertLevel } from "@/api/portal/hooks/chats";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { openHere } from "@/components/ui/list-name";
import { Loading, NotLoaded } from "@/components/ui/say";
import { isChannel } from "@/lib/chat/list";
import { LEVELS, otherOf } from "@/lib/chat/words";
import { whyNot } from "@/lib/discussion";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import type { Navigate } from "../address";
import { Somebody } from "../ChatPicture";
import { useChatPlace } from "../place";
import { ChatFiles } from "./Message";
import { Side } from "./Side";

const projectAt = (id: string, rest = "") => `/projects/${encodeURIComponent(id)}${rest}`;

/** What the reader is alerted about, who is in the chat, and what was named and sent in it. */
export function About({ inProject, onNavigate, onClose }: { /** The chat is shown in its project. */ inProject: boolean; onNavigate: Navigate; onClose: () => void }) {
  const { chat } = useChatPlace();
  const { data, isError, refetch } = useAboutChat(chat.id);
  const about = `About this ${isChannel(chat) ? "channel" : "chat"}`;
  return (
    <Side name={about} title={isChannel(chat) ? about : "About"} onClose={onClose}>
      <div className="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)] content-start gap-4 overflow-y-auto p-3.5">
        <Level />
        {chat.kind === "project" && !inProject && (
          <div><Button asChild variant="outline"><a href={inBase(projectAt(chat.id))} onClick={openHere(() => onNavigate(projectAt(chat.id)))}><FolderKanban aria-hidden />Open the project</a></Button></div>
        )}
        {!data && !isError && <Loading />}
        {!data && isError && <NotLoaded small what="What is in this chat" onRetry={() => void refetch()} />}
        {data && <Known about={data} onNavigate={onNavigate} />}
      </div>
    </Side>
  );
}

function Known({ about: { people, work, files, kept_days }, onNavigate }: { about: ChatAbout; onNavigate: Navigate }) {
  const { chat } = useChatPlace();
  return (
    <>
      <People people={people} />
      {chat.kind !== "general" && <Part label="Work items" count={work.length} none="None were named here yet."><WorkItems work={work} onNavigate={onNavigate} /></Part>}
      <Part label="Files" count={files.length} none="No files yet."><ChatFiles files={files} pictures={false} /></Part>
      {kept_days !== undefined && <p className="text-muted-foreground">Messages and their files are deleted after {plural(kept_days, "day")}.</p>}
    </>
  );
}

function Part({ label, count, none, children }: { label: string; count: number; none?: string; children?: ReactNode }) {
  return (
    <section aria-label={label} className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <h4 className="flex items-baseline justify-between gap-2 text-xs font-semibold text-muted-foreground">{label}{count > 0 && <span className="font-normal tabular-nums">{count}</span>}</h4>
      {count > 0 ? children : <p className="text-muted-foreground">{none}</p>}
    </section>
  );
}

function Level() {
  const { chat } = useChatPlace();
  const change = useAlertLevel(chat.id);
  const set = (level: AlertLevel, was?: AlertLevel) =>
    change.mutate(level, {
      onSuccess: () => toast({ text: LEVELS.find((l) => l.value === level)!.said, undo: was && (() => set(was)) }),
      onError: (e) => toast({ text: `It was not changed: ${whyNot(e)}` }),
    });
  return <RadioField plain label="Alert me about" value={change.isPending ? change.variables : chat.level} onChange={(to) => set(to, chat.level)} options={LEVELS.map(({ value, label }) => ({ value, label }))} />;
}

function People({ people }: { people: ChatPerson[] }) {
  const { chat, me } = useChatPlace();
  const project = chat.kind === "project";
  return (
    <Part label={project ? "On the project’s team" : chat.kind === "general" ? "In this channel" : "In this chat"} count={people.length}>
      {chat.kind === "general" && <p className="text-muted-foreground">Everyone with an account here is in General. Nobody has to be added.</p>}
      <ul>
        {people.map((p) => (
          <li key={p.email} className="flex min-h-9.5 items-center gap-2.5">
            <Somebody person={p} />
            <span className="min-w-0 truncate" title={p.email}><bdi>{p.name}</bdi>{p.email.toLowerCase() === me.email.toLowerCase() && <span className="text-muted-foreground"> you</span>}{p.left && <span className="text-muted-foreground"> no longer here</span>}</span>
          </li>
        ))}
      </ul>
      {project && <p className="text-muted-foreground">Who is here follows the team. A Lead adds people on the project’s Team page.</p>}
      {otherOf(chat) && chat.why_not !== "left" && <p className="text-muted-foreground">To bring in someone else, start a new chat. They do not see this one.</p>}
    </Part>
  );
}

function WorkItems({ work, onNavigate }: { work: string[]; onNavigate: Navigate }) {
  const { chat } = useChatPlace();
  return (
    <ul className="flex flex-wrap gap-x-4 gap-y-1">
      {work.map((reference) => {
        const to = projectAt(chat.id, `/work/${encodeURIComponent(reference)}`);
        return (
          <li key={reference} className="flex min-h-7 items-center gap-1.5 max-md:min-h-11">
            <SquareCheck aria-hidden className="size-4 text-muted-foreground" />
            {chat.kind === "project" ? <a href={inBase(to)} onClick={openHere(() => onNavigate(to))} className="inline-flex items-center text-link underline underline-offset-2 max-md:min-h-11 max-md:min-w-11">{reference}</a> : reference}
          </li>
        );
      })}
    </ul>
  );
}
