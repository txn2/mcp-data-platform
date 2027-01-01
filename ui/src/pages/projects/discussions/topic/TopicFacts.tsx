import { FolderOpen, Pencil } from "lucide-react";

import type { TopicPage, TopicWork } from "@/api/portal/hooks/projectTopics";
import type { EventFile } from "@/api/portal/types";
import { nameIn } from "@/components/discussion/CommentCard";
import { OneFile } from "@/components/discussion/PageFacts";
import { Button, IconButton } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { PersonPicture, When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { LinkTo } from "../../parts";
import { toProject, toWork, type Navigate } from "../../words";
import { Fact } from "../../work/item/ThingHead";
import { TopicTag } from "../TopicMarks";
import { toTagged } from "../topicWords";

interface FactsProps {
  project: string;
  topic: TopicPage;
  names: Record<string, string>;
  /** Everybody who wrote in it, whoever started it first. */
  people: string[];
  /** The reader makes work items here. */
  writes: boolean;
  onEdit: () => void;
  onNavigate: Navigate;
}

/** What stands beside a topic: its tags, the work made from it, its files and who takes part. */
export function TopicFacts({ project, topic: t, names, people, writes, onEdit, onNavigate }: FactsProps) {
  const files = filesOf(t);
  return (
    <dl aria-label="Facts" className="grid grid-cols-[minmax(0,1fr)] divide-y rounded-xl border bg-card px-3.5 py-1">
      <Fact label="Started" sub={<When at={t.started.at} />}><Someone names={names} email={t.started.email} /></Fact>
      <Fact label="Tags" change={t.can.change && <IconButton label="Edit tags" size="icon-sm" onClick={onEdit}><Pencil aria-hidden /></IconButton>}>
        {t.tags.length === 0 ? <span className="text-muted-foreground">None</span> : (
          <span className="flex flex-wrap gap-1">{t.tags.map((tag) => <LinkTo key={tag} to={toTagged(project, tag)} onNavigate={onNavigate} title={`Topics with the tag “${tag}”`}><TopicTag>{tag}</TopicTag></LinkTo>)}</span>
        )}
      </Fact>
      <Fact label="Work items" sub={t.work.length === 0 && writes && "Make one from any message here."}>
        {t.work.length === 0 ? <span className="text-muted-foreground">None</span> : <span className="grid gap-1">{t.work.map((w) => <WorkLink key={w.reference} project={project} work={w} onNavigate={onNavigate} />)}</span>}
      </Fact>
      <Fact label={files.length > 0 ? `Files ${files.length}` : "Files"}>
        {files.length === 0 ? <span className="text-muted-foreground">None</span> : <Files project={project} files={files} onNavigate={onNavigate} />}
      </Fact>
      <Fact label={`Taking part ${people.length}`} sub="Told of new replies">
        <span className="grid gap-1">{people.map((p) => <Someone key={p} names={names} email={p} />)}</span>
      </Fact>
    </dl>
  );
}

const Someone = ({ names, email }: { names: Record<string, string>; email: string }) => (
  <span className="flex min-w-0 items-center gap-1.75"><PersonPicture name={names[email.toLowerCase()]} email={email} /><bdi className="truncate">{nameIn(names, email)}</bdi></span>
);

/** Every file of the topic once, the last first. */
function filesOf(t: TopicPage): EventFile[] {
  const all = t.events.filter((e) => !e.deleted_at).flatMap((e) => e.files ?? []);
  return [...new Map(all.map((f) => [f.resource_id, f])).values()].reverse();
}

function Files({ project, files, onNavigate }: { project: string; files: EventFile[]; onNavigate: Navigate }) {
  const folder = toProject(project, "/resources/discussions");
  return (
    <span className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-1">
      {files.map((f) => <OneFile key={f.resource_id} file={f} />)}
      <Button asChild variant="link" size="sm" className="px-0"><a href={inBase(folder)} onClick={openHere(() => onNavigate(folder))}><FolderOpen aria-hidden />Open in Resources</a></Button>
    </span>
  );
}

/** A work item that was made from the topic. */
export function WorkLink({ project, work: w, onNavigate }: { project: string; work: TopicWork; onNavigate: Navigate }) {
  return <LinkTo to={toWork(project, w.reference)} onNavigate={onNavigate} className="text-link"><span className="wrap-anywhere"><span className="font-medium">{w.reference}</span> {w.title}</span></LinkTo>;
}
