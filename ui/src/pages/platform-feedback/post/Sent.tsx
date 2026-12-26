import { useResend, type PostPage, type Told } from "@/api/admin/hooks/platformFeedback";
import { useNames } from "@/api/portal/hooks/names";
import { kindLabel } from "@/components/share/destinations";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { whyNot } from "@/lib/discussion";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { Part } from "@/pages/knowledge/parts/ThingPage";
import { SETTINGS, type Go } from "../words";
import { LongText } from "./LongText";

function How({ told: { status, tries, at } }: { told: Told }) {
  if (status === "failed") return <Status tone="bad" word={`Not delivered after ${plural(tries, "attempt")}`} />;
  if (status === "waiting") return <Status tone="wait" word="Waiting to be sent" />;
  return <span className="inline-flex items-baseline gap-1"><Status tone="ok" word={status === "inbox" ? "In the Inbox" : "Sent"} /><When at={at} /></span>;
}

function One({ name, about, told, onAgain, busy }: { name: string; about?: string; told: Told; onAgain?: () => void; busy?: boolean }) {
  return (
    <li className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-0.5 border-b py-2 last:border-b-0">
      <b className="font-semibold wrap-anywhere">{name}</b>
      {about && <span className="text-muted-foreground">{about}</span>}
      <How told={told} />
      {told.status === "failed" && told.error && <LongText text={told.error} most={160} what={`Error for ${name}`} />}
      {onAgain && <Button type="button" variant="outline" busy={busy && "Sending…"} aria-label={`Send again to ${name}`} onClick={onAgain}>Send again</Button>}
    </li>
  );
}

/** Why nobody was told, as far as that is known. */
function Nobody({ post, go }: { post: PostPage; go: Go }) {
  if (post.has_channels) return <p>No messages. No channel was selected in Settings when this was posted, or the messages have expired.</p>;
  return (
    <>
      <p>None. No channel is selected in Settings.</p>
      <div><Button type="button" variant="outline" onClick={() => go(SETTINGS)}>Open Settings</Button></div>
    </>
  );
}

/** Who was told about the post, and whether it arrived. */
export function Sent({ post, go }: { post: PostPage; go: Go }) {
  const resend = useResend(post.id);
  const names = useNames(post.people.map((p) => p.person));
  const again = (channel: string) => resend.mutate(channel, {
    onSuccess: () => toast({ text: `The message is being sent to ${channel} again` }),
    onError: (e) => toast({ text: `The message could not be sent again: ${whyNot(e)}` }),
  });
  const aboutOf = ({ kind, status, can_resend: can }: Told) => (kind ? `${kindLabel(kind)}${status === "failed" && !can ? ". This channel is no longer selected in Settings" : ""}` : "This channel was deleted");
  return (
    <Part title="Sent to channels">
      {post.channels.length === 0 && <Nobody post={post} go={go} />}
      <ul className="empty:hidden">
        {post.channels.map((told) => {
          const { channel = "" } = told;
          return <One key={channel} name={channel} about={aboutOf(told)} told={told} busy={resend.isPending && resend.variables === channel} onAgain={told.status === "failed" && told.can_resend ? () => again(channel) : undefined} />;
        })}
      </ul>
      {post.people.length > 0 && (
        <>
          <h3 className="font-semibold">Notified people</h3>
          <ul>{post.people.map((told) => <One key={told.person} name={names[(told.person ?? "").toLowerCase()] ?? told.person ?? ""} told={told} />)}</ul>
        </>
      )}
      {post.channels.length + post.people.length > 0 && <p className="text-muted-foreground">Only the first report is sent.</p>}
    </Part>
  );
}
