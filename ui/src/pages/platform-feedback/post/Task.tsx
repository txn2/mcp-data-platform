import { useForgetTask, useTask, type Post } from "@/api/admin/hooks/platformFeedback";
import { Button } from "@/components/ui/button";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { whyNot } from "@/lib/discussion";
import { toast } from "@/lib/toast";
import { InnerLink } from "@/pages/connections/InnerLink";
import { StateMark } from "@/pages/projects/work/StateMark";
import { toWork } from "@/pages/projects/words";
import type { Go } from "../words";

const GONE = 404;

/** The task that was made from the post, and how it stands. */
export function Task({ post, task, go }: { post: Post; task: string; go: Go }) {
  const { data, error, refetch } = useTask(task);
  const forget = useForgetTask(post.id);
  const item = data?.work_item;
  const remove = () => forget.mutate(undefined, {
    onSuccess: () => toast({ text: "The post has no task now. The task itself was not changed." }),
    onError: (e) => toast({ text: `The task was not removed from the post: ${whyNot(e)}` }),
  });
  if (!data && !error) return <LoadingRows rows={1} />;
  if (error && (error as { status?: number }).status !== GONE) return <NotLoaded small what="The task" onRetry={() => void refetch()} />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-0.5 border-t pt-2">
      <h3 className="font-medium text-soft-foreground">Task</h3>
      {item
        ? <><InnerLink to={toWork(item.project, item.reference)} go={go}>{item.reference} {item.title}</InnerLink><StateMark state={item.state} /></>
        : <p>There is a task for this in a project that you are not in, or it was deleted.</p>}
      <Button type="button" variant="link" className="px-0" busy={forget.isPending && "Removing…"} onClick={remove}>Remove it from this post</Button>
    </div>
  );
}
