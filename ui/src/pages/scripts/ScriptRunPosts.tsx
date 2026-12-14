import { useRunPosts, type RunPost } from "@/api/portal/hooks/channels";
import { StatusBadge } from "@/components/cards/StatusBadge";
import { RunMessage } from "./RunMessage";

// STATUS_VARIANT tints a post's delivery: delivered, given up on, or waiting.
const STATUS_VARIANT: Record<RunPost["status"], "success" | "error" | "neutral"> = {
  sent: "success",
  failed: "error",
  queued: "neutral",
};

// ScriptRunPosts lists what a run posted to notification channels, and sent to
// people by name (#3044), with platform.notify and platform.publish (#1723),
// and whether each arrived. A
// run that posted nothing shows nothing: most runs post nothing, and a line
// saying so under every run would be noise.
export function ScriptRunPosts({
  scriptId,
  runId,
  onNavigate,
}: {
  scriptId: string;
  runId: string;
  onNavigate: (path: string) => void;
}) {
  const { data } = useRunPosts(scriptId, runId);
  const all = data?.posts ?? [];
  const posts = all.filter((p) => !p.recipients);
  return (
    <>
      {all
        .filter((p) => p.recipients)
        .map((p) => (
          <RunMessage key={p.queued_at} post={p} onNavigate={onNavigate} />
        ))}
      {posts.length > 0 && <ChannelPosts posts={posts} />}
    </>
  );
}

function ChannelPosts({ posts }: { posts: RunPost[] }) {
  return (
    <ul className="space-y-1 text-xs" data-testid="run-posts">
      {posts.map((p) => (
        <li key={`${p.channel}-${p.queued_at}`} className="flex flex-wrap items-center gap-2">
          <span className="font-medium">Posted to {p.channel}</span>
          <span className="text-muted-foreground">{p.title}</span>
          <StatusBadge variant={STATUS_VARIANT[p.status] ?? "neutral"}>{p.status}</StatusBadge>
          {p.deliveries > 1 && (
            <span className="text-muted-foreground">
              {p.sent} of {p.deliveries} delivered
            </span>
          )}
          {(p.opted_out ?? 0) > 0 && (
            <span className="text-amber-700 dark:text-amber-400" data-testid="run-post-opted-out">
              {optedOutText(p.opted_out ?? 0, p.deliveries)}
            </span>
          )}
          <ReplyToLine post={p} />
          {p.last_error && (
            <span className="basis-full truncate text-destructive" title={p.last_error}>
              {p.last_error}
            </span>
          )}
        </li>
      ))}
    </ul>
  );
}

// optedOutText says how many of a list a post did not reach because they
// turned email notifications off (#2743): a feed that stopped reaching
// someone shows on the run that sent it.
export function optedOutText(optedOut: number, deliveries: number): string {
  const total = optedOut + deliveries;
  return `${optedOut} of ${total} recipient${total === 1 ? "" : "s"} opted out of email`;
}

// ReplyToLine says where replies to an email post go, and when the script's
// reply_to was not used, why and what the post went with instead (#2903).
function ReplyToLine({ post }: { post: RunPost }) {
  if (post.reply_to_refused) {
    const fallback = post.reply_to
      ? `Sent with the channel's Reply-To, ${post.reply_to}.`
      : "Replies go to the platform's sender address.";
    return (
      <span className="basis-full text-amber-700 dark:text-amber-400" data-testid="run-post-reply-to-refused">
        The script&apos;s reply_to {post.reply_to_refused}, so it was not used. {fallback}
      </span>
    );
  }
  if (!post.reply_to) return null;
  return (
    <span className="basis-full text-muted-foreground" data-testid="run-post-reply-to">
      Reply-To <span className="font-mono text-foreground">{post.reply_to}</span>
      {post.reply_to_from === "sender" ? ", from the script" : ", the channel's"}
    </span>
  );
}
