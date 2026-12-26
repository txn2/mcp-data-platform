import { useState } from "react";
import { ChevronDown } from "lucide-react";

import type { Post, PostStatus } from "@/api/admin/hooks/platformFeedback";
import { useName } from "@/api/portal/hooks/names";
import type { Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { Part } from "@/pages/knowledge/parts/ThingPage";
import { useIsMe } from "@/pages/knowledge/parts/useIsMe";
import { TextMenu } from "@/pages/projects/frame/TextMenu";
import { sayStatus, STATUS, type Go } from "../words";
import { LongText } from "./LongText";
import { Task } from "./Task";
import { TaskSheet } from "./TaskSheet";

/** Who decided, and when. */
function Who({ post }: { post: Post }) {
  const { status_changed_by: by, status_changed_at: at, status } = post;
  const name = useName(by);
  const me = useIsMe(by);
  if (!by || !at) return null;
  const who = me ? "you" : (name ?? by);
  const did = { open: `Marked as open by ${me ? "you" : who}`, planned: `Decided by ${who}`, done: `Marked as shipped by ${who}`, declined: `Decided by ${who}` }[status];
  return <p className="text-muted-foreground">{did} <When at={at} /></p>;
}

/** What an agent is told that reports the same thing again. */
const TOLD: Record<PostStatus, (post: Post) => string> = {
  open: (p) => `${p.status_changed_by ? "" : "No decision yet. "}If an agent reports the same problem again, the report is added to this post.`,
  planned: () => "If an agent reports the same problem again, the report is still added to this post.",
  done: (p) => `Agents that report the same problem again are informed that it was fixed in ${p.status_release || "a release"}. Their reports are not counted. If the change does not solve the problem, mark the post as open again.`,
  declined: () => "Agents that report the same problem again receive the reason. Their reports are not counted.",
};

const mayBecomeTask = ({ status, task }: Post) => !task && (status === "open" || status === "planned");

function Reason({ post: { status, status_reason: reason } }: { post: Post }) {
  if (status !== "declined" || !reason) return null;
  return <div><h3 className="font-medium text-soft-foreground">Reason</h3><LongText text={reason} what="Reason" /></div>;
}

/** What is done about the post, and what can be. */
export function Decision({ post, actions, busy, go }: { post: Post; actions: Action[]; busy: boolean; go: Go }) {
  const [making, setMaking] = useState(false);
  const { status } = post;
  const undecided = status === "open";
  return (
    <Part title="Decision">
      <Status word={sayStatus(post)} tone={STATUS[status].tone} />
      <Who post={post} />
      <Reason post={post} />
      <p className="wrap-anywhere">{TOLD[status](post)}</p>
      {post.task && <Task post={post} task={post.task} go={go} />}
      <div className="flex flex-wrap gap-2">
        {busy ? <Button type="button" busy="Saving…">Save</Button> : <TextMenu text={<>{undecided ? "Decide" : "Change"}<ChevronDown aria-hidden /></>} groups={[actions]} variant={undecided ? "default" : "outline"} className="" />}
        {mayBecomeTask(post) && <Button type="button" variant="ghost" className="text-link" onClick={() => setMaking(true)}>Create task…</Button>}
      </div>
      {making && <TaskSheet post={post} onClose={() => setMaking(false)} />}
    </Part>
  );
}
