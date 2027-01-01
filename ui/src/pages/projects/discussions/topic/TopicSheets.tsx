import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { toastWithUndo, undoChange } from "@/api/changes";
import { refreshTopics, TOPIC_TAGS_MAX, TOPIC_TITLE_MAX, useChangeTopic, useDeleteTopic, useLinkWork, type TopicChange, type TopicPage } from "@/api/portal/hooks/projectTopics";
import { useBoard } from "@/api/portal/hooks/work";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { whyNot } from "@/lib/discussion";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { AskSheet } from "../../frame/AskSheet";
import { SheetButtons } from "../../parts";
import { NewItemSheet } from "../../work/NewItemSheet";
import { TITLE_MAX } from "../../work/workWords";
import { toTopic } from "../topicWords";
import { useTopicTagSource } from "../useTopicTagSource";
import type { Making } from "./useTopicActions";

interface SheetProps {
  project: string;
  topic: TopicPage;
  onClose: () => void;
}

export function EditTopicSheet({ project, topic: t, onClose }: SheetProps) {
  // What others change while this is open stays as they made it.
  const [was] = useState({ title: t.title, tags: t.tags });
  const [title, setTitle] = useState(was.title);
  const [tags, setTags] = useState(was.tags);
  const source = useTopicTagSource(project);
  const save = useChangeTopic(project, t.id);
  const change: TopicChange = { ...(title.trim() !== was.title && { title: title.trim() }), ...(tags.join("\n") !== was.tags.join("\n") && { tags }) };
  const changed = Object.keys(change).length > 0;
  return (
    <Sheet
      open
      kind="small"
      title="Edit title and tags"
      dirty={changed}
      busy={save.isPending}
      onClose={onClose}
      onSubmit={() => (changed ? save.mutate(change, { onSuccess: () => { onClose(); toast({ text: "Topic saved" }); } }) : onClose())}
      failure={save.isError && <Note tone="error" title="The topic could not be saved">{whyNot(save.error)}</Note>}
      footer={<SheetButtons busy={save.isPending} doing="Saving…" onClose={onClose}>Save</SheetButtons>}
    >
      <TextField label="Title" required missing="Enter a title." max={TOPIC_TITLE_MAX} value={title} onChange={setTitle} />
      <PickManyField label="Tags" empty="Add a tag" max={TOPIC_TAGS_MAX} source={source} value={tags} onChange={setTags} />
    </Sheet>
  );
}

/** Asks before a topic goes, and says what stays. */
export function DeleteTopicSheet({ project, topic: t, onClose, onGone }: SheetProps & { onGone: () => void }) {
  const qc = useQueryClient();
  const gone = useDeleteTopic(project, t.id);
  const go = () => gone.mutate(undefined, {
    onSuccess: ({ undo }) => {
      onGone();
      toastWithUndo("Topic deleted", undo && (() => undoChange(undo)), () => refreshTopics(qc, project), "Topic restored");
    },
  });
  const [files, work] = [t.files, t.work.length];
  return (
    <AskSheet title="Delete this topic?" danger act="Delete topic" busy={gone.isPending && "Deleting…"} failure={gone.isError && `The topic could not be deleted. ${whyNot(gone.error)}`} onClose={onClose} onAct={go}>
      <p><b className="font-semibold">{t.title}</b></p>
      <p>{t.replies > 0 ? `It is deleted with its ${plural(t.replies, "reply", "replies")}` : "It is deleted"} for everyone in the project.</p>
      {files > 0 && <p>{files === 1 ? "Its file stays" : `Its ${files} files stay`} in the project’s Resources.</p>}
      {work > 0 && <p>{work === 1 ? `The work item made from it, ${t.work[0]!.reference}, stays` : `The ${work} work items made from it stay`}.</p>}
    </AskSheet>
  );
}

/** Characters that would end the words of a link are left out of them. */
const linkWords = (text: string) => text.replace(/[\\[\]*_`<]/g, "\\$&");

/** A work item with the words of a message, and a link back to it. The topic then names the work item. */
export function MakeItemSheet({ project, topic: t, making, onClose }: SheetProps & { making: Making }) {
  const link = useLinkWork(project, t.id, (e, reference) => toast({ text: `${reference} was created, and could not be linked to the topic: ${whyNot(e)}` }));
  const { data } = useBoard(project);
  const from = `From the topic [${linkWords(t.title)}](${inBase(toTopic(project, t.id))}#comment-${making.event})`;
  const start = { title: t.title.slice(0, TITLE_MAX), text: `${making.text}\n\n${from}`.trim() };
  return <NewItemSheet project={project} epics={data?.epics ?? []} start={start} onClose={onClose} onMade={({ reference }) => link.mutate({ reference, event: making.event })} />;
}
