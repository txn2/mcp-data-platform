import { useRef, useState } from "react";

import { TOPIC_TAGS_MAX, TOPIC_TITLE_MAX, useStartTopic } from "@/api/portal/hooks/projectTopics";
import type { FeedbackTarget } from "@/api/portal/types";
import { newDraft } from "@/components/discussion/drafts";
import { MessageField } from "@/components/discussion/MessageField";
import { useWriting } from "@/components/discussion/useWriting";
import { Button } from "@/components/ui/button";
import { DialogClose } from "@/components/ui/dialog";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { whyNot } from "@/lib/discussion";
import { dropDraft, keepDraft, readDraft } from "@/lib/drafts";
import { toast } from "@/lib/toast";
import { useTopicTagSource } from "./useTopicTagSource";

interface TopicHead {
  title: string;
  tags: string[];
}

/** What a topic starts with that is made of something else, such as a message of the chat (#3602). */
export interface TopicStart {
  /** What it is made of: its text is kept apart from that of any other new topic. */
  from: string;
  title: string;
  text: string;
}

/** What its drafts are kept under. */
const aboutOf = (project: string, start?: TopicStart) => (start ? `${project}-${start.from}` : project);

/** The title and the tags, kept in this browser with the message until the topic is posted. */
function useTopicHead(about: string, title: string) {
  const key = newDraft(`topic-head-of-${about}`);
  const [head, setHead] = useState(() => readDraft<TopicHead>(key)?.value ?? { title, tags: [] });
  const change = (to: Partial<TopicHead>) => {
    const next = { ...head, ...to };
    setHead(next);
    keepDraft(key, next);
  };
  return [head, change, () => dropDraft(key)] as const;
}

/** Starts a topic: its title, the first message with its files, and tags. */
export function NewTopicSheet({ project, start: made, onClose, onPosted }: { project: string; start?: TopicStart; onClose: () => void; onPosted: (id: string) => void }) {
  const [target] = useState<FeedbackTarget>({ type: "project", id: project });
  const about = aboutOf(project, made);
  const given = made?.title ?? "";
  const [{ title, tags }, change, forget] = useTopicHead(about, given);
  const [empty, setEmpty] = useState(false);
  const writing = useWriting({ target, draft: newDraft(`topics-of-${about}`), start: made?.text });
  const box = useRef<HTMLDivElement>(null);
  const start = useStartTopic(project);
  const source = useTopicTagSource(project);
  const send = () => {
    setEmpty(writing.empty);
    if (writing.empty) box.current?.querySelector("textarea")?.focus();
    if (writing.empty || !writing.sendable) return;
    start.mutate({ title: title.trim(), tags, body: writing.text.trim(), ...writing.attachments }, {
      onSuccess: ({ id }) => {
        writing.posted(writing.text);
        forget();
        onPosted(id);
        toast({ text: "Topic posted" });
      },
    });
  };
  return (
    <Sheet
      open
      title="New topic"
      dirty={title !== given || tags.length > 0 || writing.changed}
      busy={start.isPending}
      question={{ title: "Discard this topic?", text: "It has not been posted.", leave: "Discard", stay: "Keep editing" }}
      onClose={() => { writing.giveUp(); forget(); onClose(); }}
      onSubmit={send}
      failure={start.isError && <Note tone="error" title="The topic could not be posted">{whyNot(start.error)} Your text is kept.</Note>}
      footer={<><DialogClose asChild><Button type="button" variant="outline" disabled={start.isPending}>Cancel</Button></DialogClose><Button type="submit" busy={start.isPending && "Posting…"}>Post topic</Button></>}
    >
      <TextField label="Title" required missing="Enter a title, such as “Parking at Old Mill”." max={TOPIC_TITLE_MAX} example="Parking at Old Mill" value={title} onChange={(to) => change({ title: to })} />
      <div ref={box} className="grid grid-cols-[minmax(0,1fr)] gap-1">
        <b aria-hidden className="font-semibold">Message</b>
        <MessageField target={target} label="Message" placeholder="Ask a question or propose something. @ names someone, # a work item." rows={7} files={writing.files} notes={writing.notes} value={writing.text} onChange={(t) => { writing.setText(t); setEmpty(false); }} />
        {empty && <p role="alert" className="text-destructive">Enter a message.</p>}
      </div>
      <PickManyField label="Tags" empty="Add a tag" max={TOPIC_TAGS_MAX} source={source} value={tags} onChange={(to) => change({ tags: to })} />
      <p className="text-muted-foreground">Everyone who can open this project can read the topic and reply. Its leads, and others who chose to be told of every new topic, find it in their Inbox.</p>
    </Sheet>
  );
}
