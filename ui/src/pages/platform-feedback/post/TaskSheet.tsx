import { useState } from "react";

import { useMakeTask, type Post } from "@/api/admin/hooks/platformFeedback";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { whyNot } from "@/lib/discussion";
import { inBase } from "@/lib/inApp";
import { useProjectSource } from "@/pages/projects/projectSource";
import { TEXT_MAX, TITLE_MAX } from "@/pages/projects/work/workWords";
import { BASE, titleOf } from "../words";

const cut = (text: string, most: number) => ([...text].length > most ? `${[...text].slice(0, most - 1).join("").trimEnd()}…` : text);

/** The post in words, for whoever does the task. */
function textOf(post: Post): string {
  const parts = post.kind === "blocked"
    ? [["Goal of the agent", post.trying_to], ["Problem", post.blocked_by], ["Suggested solution", post.suggestion]]
    : [["Suggestion", post.proposal], ["Observation", post.observed], ["Expected benefit", post.benefit]];
  const said = parts.filter(([, text]) => text).map(([label, text]) => `**${label}**\n\n${text}`);
  return [...said, `From Platform feedback: ${window.location.origin}${inBase(`${BASE}/${encodeURIComponent(post.id)}`)}`].join("\n\n");
}

type Making = ReturnType<typeof useMakeTask>;

const BEFORE = { title: "The task could not be created", close: "Cancel", go: "Create task" };
/** The task exists, and only the post does not know it yet: that is all that is tried again. */
const halfDone = (item: { reference: string }) => ({ title: `${item.reference} was created, but it is not linked to this post yet`, close: "Close", go: "Link again" });

function failureOf(make: Making, title: string) {
  if (!make.error || make.busy) return undefined;
  return <Note tone="error" title={title}>{whyNot(make.error)}{make.item ? "" : " Your entries are still here."}</Note>;
}

/** Makes a task of a post in a project. */
export function TaskSheet({ post, onClose }: { post: Post; onClose: () => void }) {
  const [start] = useState(() => ({ title: cut(titleOf(post), TITLE_MAX), text: textOf(post) }));
  const [project, setProject] = useState<string | null>(null);
  const [title, setTitle] = useState(start.title);
  const [text, setText] = useState(start.text);
  const source = useProjectSource();
  const make = useMakeTask(post.id);
  const { item, busy } = make;
  const says = item ? halfDone(item) : BEFORE;
  const changed = project !== null || title !== start.title || text !== start.text;
  const send = () => make.run({ project: project!, title: title.trim(), text: text.trim() }).then(onClose, () => undefined);
  return (
    <Sheet
      open
      onClose={onClose}
      title="New task"
      about="Creates a work item in a project and links it to this post."
      dirty={!item && changed}
      busy={busy}
      onSubmit={() => void send()}
      failure={failureOf(make, says.title)}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>{says.close}</Button><Button type="submit" busy={busy && "Saving…"}>{says.go}</Button></>}
    >
      {item ? <p>{item.reference} {item.title}</p> : (
        <>
          <PickOneField label="Project" required missing="Choose a project." source={source} value={project} onChange={setProject} />
          <TextField label="Title" required missing="Enter a title." max={TITLE_MAX} value={title} onChange={setTitle} />
          <TextAreaField label="Description" rows={10} max={TEXT_MAX} value={text} onChange={setText} />
        </>
      )}
    </Sheet>
  );
}
