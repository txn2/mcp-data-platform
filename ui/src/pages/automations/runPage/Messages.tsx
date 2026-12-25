import { useRunPosts, type Post, type Recipient } from "@/api/automations/run";
import { Button } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { Note } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { plural, sayCount } from "@/lib/values";
import { Few } from "../parts/Few";
import { usePeople } from "../parts/useYou";
import { linkTo } from "../routes";
import { fileAddress, quoted, type Navigate } from "../words";

const EMAIL: Record<Recipient["email"], string> = { sent: "Email sent", queued: "Email on its way", daily: "In the daily email", failed: "Email failed", off: "Has turned emails off" };
const ends = (text: string) => (/[.!?]$/.test(text) ? text : `${text}.`);

function Person({ to: r, name }: { to: Recipient; name: string }) {
  return (
    <li className="grid gap-0.5 border-t py-1.5 first:border-t-0">
      <span className="wrap-anywhere">{name}</span>
      <span className={r.email === "failed" ? "text-xs text-destructive wrap-anywhere" : "text-xs text-muted-foreground"}>
        {EMAIL[r.email]}{r.error && `: ${r.error}`}{r.access === "given" && ". This run gave them access to the file"}
      </span>
    </li>
  );
}

const failedFirst = (a: Recipient, b: Recipient) => Number(b.email === "failed") - Number(a.email === "failed");

/** A message to people by name: who got it, how, and who did not. */
function ToPeople({ post, go }: { post: Post; go: Navigate }) {
  const people = [...(post.recipients ?? [])].sort(failedFirst);
  const names = usePeople([...people.map((r) => r.person), ...(post.not_sent ?? []).map((n) => n.person)]);
  const failed = people.filter((r) => r.email === "failed").length;
  const to = post.asset_id && fileAddress({ kind: "asset", id: post.asset_id });
  return (
    <div className="grid gap-1.5">
      <div>
        {to ? <ItemLink name={post.title} href={linkTo(to)} onOpen={() => go(to)} /> : <b className="wrap-anywhere">{post.title}</b>}
        <p>To {plural(people.length, "person", "people")}, {people.length === 1 ? "in the" : "all in their"} Inbox{failed > 0 && <>. <span className="text-destructive">{sayCount(failed)} did not get the email</span></>}.</p>
      </div>
      <Few items={people}>{(shown) => <ul>{shown.map((r) => <Person key={r.person} to={r} name={names(r.person)} />)}</ul>}</Few>
      {post.not_sent?.map((n) => <p key={n.person} className="text-xs text-muted-foreground wrap-anywhere">Not sent to {names(n.person)}: {ends(n.reason)}</p>)}
    </div>
  );
}

function arrived(p: Post): string {
  if (p.status === "queued") return "On its way.";
  if (p.deliveries <= 1) return p.status === "sent" ? "Arrived." : "It did not arrive.";
  return `${sayCount(p.sent)} of ${sayCount(p.deliveries)} arrived.`;
}

/** Where answers to it go, and why not to the address the code gave. */
function Answers({ post: p }: { post: Post }) {
  const to = p.reply_to ? `Answers go to ${p.reply_to}.` : "";
  if (p.reply_to_refused) return <span className="text-xs text-warn wrap-anywhere">The address for answers in the code was not used: it {ends(p.reply_to_refused)} {to || "Answers go to the sender address of the portal."}</span>;
  return to && <span className="text-xs text-muted-foreground wrap-anywhere">{to}</span>;
}

function ToChannel({ post: p }: { post: Post }) {
  return (
    <li className="grid gap-0.5 border-t py-1.5 first:border-t-0">
      <span className="wrap-anywhere">Posted to the channel {quoted(p.channel ?? "")}: <b>{p.title}</b></span>
      <span className={p.failed > 0 ? "text-xs text-destructive wrap-anywhere" : "text-xs text-muted-foreground"}>{arrived(p)}{p.failed > 0 && p.last_error && ` ${sayCount(p.failed)} failed: ${ends(p.last_error)}`}</span>
      {p.opted_out ? <span className="text-xs text-muted-foreground">{plural(p.opted_out, "person", "people")} {p.opted_out === 1 ? "has" : "have"} turned emails off.</span> : null}
      <Answers post={p} />
    </li>
  );
}

/** The messages a run sent, to people and to channels. Nothing for one that sent none. */
export function Messages({ automation, run, status, go }: { automation: string; run: string; status: string; go: Navigate }) {
  const { data, isError, refetch } = useRunPosts(automation, run, status, true);
  if (isError && !data) return <Note tone="error" title="Its messages could not be read">Nothing was sent again. <Button type="button" variant="link" className="px-0" onClick={() => void refetch()}>Try again</Button></Note>;
  const posts = data?.posts ?? [];
  if (posts.length === 0) return null;
  const channels = posts.filter((p) => !p.recipients);
  return (
    <DocumentCard title="Messages">
      {posts.filter((p) => p.recipients).map((p) => <ToPeople key={p.queued_at + p.title} post={p} go={go} />)}
      {channels.length > 0 && <ul>{channels.map((p) => <ToChannel key={`${p.channel}-${p.queued_at}`} post={p} />)}</ul>}
    </DocumentCard>
  );
}
