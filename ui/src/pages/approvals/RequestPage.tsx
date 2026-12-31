import { useState, type ReactNode } from "react";
import { ChevronLeft, ChevronRight, Clock, Eye, Lock, TriangleAlert } from "lucide-react";

import { ApiError } from "@/api/portal/client";
import { useOpenFormPreview } from "@/api/portal/hooks/approvals";
import { useName } from "@/api/portal/hooks/names";
import { useRequestPage, type FirstAnswer, type RequestPage as Page } from "@/api/portal/hooks/requests";
import { Crumbs, PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { MessageText } from "@/components/ui/discussion";
import { Loading, LoadingRows, Note, NotLoaded, Say } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { isHeldBy } from "@/lib/waiting";
import { useAuthStore } from "@/stores/auth";
import { About } from "./About";
import { Assigned } from "./Assigned";
import { Decided, Waits } from "./Decision";
import { ApproveSheet, DeclineSheet, type Settled, type SheetsProps } from "./DecideSheet";
import { Subject } from "./subject/Subject";
import { WithdrawDialog } from "./WithdrawDialog";
import { endsSoon, requestPath, STATUS } from "./words";

type Navigate = (path: string) => void;
const CRUMBS = (onNavigate: Navigate) => [{ label: "Approvals", onOpen: () => onNavigate("/approvals") }];

/** One request (#3332): what is asked, what a yes would do, and the answer. */
export function RequestPage({ id, onNavigate }: { id: string; onNavigate: Navigate }) {
  const { data, error, isFetching, refetch } = useRequestPage(id);
  const [settled, setSettled] = useState<Settled | null>(null);
  const missing = settled?.gone || (error instanceof ApiError && error.status === 404);
  if (missing) return <NotYours kept={settled?.kept} onNavigate={onNavigate} />;
  if (data) return <Request page={afterFirst(data, settled?.first)} settled={settled} onSettled={(s) => { setSettled(s); if (s.first) void refetch(); }} onNavigate={onNavigate} />;
  return (
    <>
      <PageHeader crumbs={CRUMBS(onNavigate)} title="Request" />
      {error ? <NotLoaded what="The request" onRetry={isFetching ? undefined : () => void refetch()} /> : <Loading label="Loading the request"><LoadingRows rows={6} /></Loading>}
    </>
  );
}

/** The page as somebody else's answer left it, until it is read again. */
function afterFirst(page: Page, first?: FirstAnswer): Page {
  if (!first || page.status !== "pending") return page;
  return { ...page, status: first.status, decided_by: first.by, closed_at: first.at, can_decide: false, can_withdraw: false, request: { ...page.request, decision_comment: first.note } };
}

function NotYours({ kept, onNavigate }: { kept?: string; onNavigate: Navigate }) {
  return (
    <>
      <PageHeader crumbs={CRUMBS(onNavigate)} title="Request" />
      <Say icon={Lock} title="Request not available" actions={<><Button type="button" onClick={() => onNavigate("/approvals")}>Go to Approvals</Button><Button type="button" variant="outline" onClick={() => onNavigate("/feedback")}>Open your Inbox</Button></>}>
        This request does not exist, or you do not have access to it. Check the link, or ask the person who sent it to you.
        {kept && <span className="mt-2 block">Your decision was not saved. Your note: “{kept}”</span>}
      </Say>
    </>
  );
}

interface RequestProps {
  page: Page;
  settled: Settled | null;
  onSettled: (settled: Settled) => void;
  onNavigate: Navigate;
}

/** Who asked, and whether that is the reader. */
function useAsker({ requested_by }: Page) {
  const me = useAuthStore((s) => s.user?.email ?? "").toLowerCase();
  return { name: useName(requested_by) ?? requested_by, mine: requested_by.toLowerCase() === me };
}

/** Where the reader goes next: an answer takes the request out of the queue, so it is kept from before. */
function useNext({ queue }: Page): string | undefined {
  const now = queue.next ?? queue.previous;
  const [next, setNext] = useState(now);
  if (now && now !== next) setNext(now);
  return next;
}

function Request({ page, settled, onSettled, onNavigate }: RequestProps) {
  const { name, mine } = useAsker(page);
  const [open, setOpen] = useState<"" | "approve" | "decline" | "withdraw">("");
  const [note, setNote] = useState("");
  const next = useNext(page);
  const waits = page.status === "pending";
  const done = (s: Settled) => {
    setOpen("");
    onSettled(s);
  };
  const sheet = { page, who: mine ? "you" : name, note, onNote: setNote, onClose: () => setOpen(""), onSettled: done };
  const me = useAuthStore((s) => s.user?.email ?? "");
  // Where it waits on somebody else, the reminder is the main button.
  const others = page.waits_on !== undefined && page.waits_on.people.length > 0 && !isHeldBy(page.waits_on, me);
  const decide = <DecideButtons blocked={Boolean(page.words.blocked)} second={others} onOpen={setOpen} />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <PageHeader
        breadcrumb={<><Crumbs crumbs={CRUMBS(onNavigate)} label="Breadcrumb" />{page.can_decide && <Queue queue={page.queue} onNavigate={onNavigate} />}</>}
        title={page.asks} 
        subtitle={<Asked page={page} name={name} />}
      />
      <Assigned page={page} />
      <Reason text={page.reason} />
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3.5 lg:grid-cols-[minmax(0,1fr)_18rem]">
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
          {waits && <Happens page={page} />}
          <Subject page={page} />
        </div>
        <aside aria-label="Decision and details" className={`grid grid-cols-[minmax(0,1fr)] gap-3.5 ${waits ? "" : "max-lg:order-first"}`}>
          {waits ? <Waits page={page} mine={mine} who={name} decide={decide} onWithdraw={() => setOpen("withdraw")} /> : <Decided page={page} mine={mine} settled={settled} next={settled ? next : undefined} onNavigate={onNavigate} />}
          <About page={page} onNavigate={onNavigate} />
        </aside>
      </div>
      {page.can_decide && <div className="sticky -bottom-3 z-10 -mx-3 flex gap-2 border-t bg-card px-3 py-2.5 shadow-lg *:flex-1 md:hidden">{decide}</div>}
      <Asking open={open} sheet={sheet} />
    </div>
  );
}

function Asking({ open, sheet }: { open: "" | "approve" | "decline" | "withdraw"; sheet: SheetsProps }) {
  if (open === "approve") return <ApproveSheet {...sheet} />;
  if (open === "decline") return <DeclineSheet {...sheet} />;
  return open === "withdraw" ? <WithdrawDialog request={sheet.page} onClose={sheet.onClose} /> : null;
}

function DecideButtons({ blocked, second, onOpen }: { blocked: boolean; second: boolean; onOpen: (what: "approve" | "decline") => void }) {
  return (
    <>
      {!blocked && <Button type="button" variant={second ? "outline" : "default"} onClick={() => onOpen("approve")}>Approve…</Button>}
      <Button type="button" variant="outline" onClick={() => onOpen("decline")}>Decline…</Button>
    </>
  );
}

/** The way through what waits, without the list in between. */
function Queue({ queue, onNavigate }: { queue: Page["queue"]; onNavigate: Navigate }) {
  if (queue.position === 0 || queue.total < 2) return null;
  const go = (to?: string) => ({ disabled: !to, onClick: () => to && onNavigate(requestPath(to)) });
  return (
    <nav aria-label="Requests to decide" className="mb-2 flex flex-wrap items-center gap-2 rounded-lg border bg-card px-3.5 py-1.5 max-md:py-2.5">
      <span className="flex-1 max-md:basis-full">{queue.position} of {queue.total} to decide</span>
      <Button type="button" variant="outline" className="max-md:flex-1" {...go(queue.previous)}><ChevronLeft aria-hidden />Previous</Button>
      <Button type="button" variant="outline" className="max-md:flex-1" {...go(queue.next)}>Next<ChevronRight aria-hidden /></Button>
    </nav>
  );
}

function Asked({ page, name }: { page: Page; name: string }) {
  const ends = page.status === "pending" ? page.expires_at : undefined;
  return (
    <span className="flex flex-wrap items-center gap-x-4 gap-y-0.5">
      <Status word={STATUS[page.status].word} />
      <span className="text-foreground">{name} asked <When at={page.created_at} />{page.by_agent && ", with an assistant"}</span>
      {ends && <span className={`inline-flex items-center gap-1 ${endsSoon(ends) ? "font-medium text-warn" : ""}`}><Clock aria-hidden className="size-3.5" />Expires <When at={ends} /></span>}
    </span>
  );
}

const LONG = 320;

function Reason({ text = "" }: { text?: string }) {
  const [whole, setWhole] = useState(false);
  if (!text) return <p className="text-muted-foreground">No reason was given.</p>;
  const long = text.length > LONG;
  const shown = long && !whole ? `${text.slice(0, LONG - 20).replace(/\s+\S*$/, "")}…` : text;
  return (
    <div className="grid justify-items-start">
      <blockquote className="border-l-3 pl-3 whitespace-pre-wrap wrap-anywhere text-soft-foreground"><MessageText text={shown} names={{}} /></blockquote>
      {long && <Button type="button" variant="link" className="px-0" aria-expanded={whole} onClick={() => setWhole(!whole)}>{whole ? "Show less" : "Show more"}</Button>}
    </div>
  );
}

/** What a yes does, in the server's words, and the way to look at the thing first. */
function Happens({ page }: { page: Page }) {
  const { approve, warning, blocked } = page.words;
  if (blocked) return <Note tone="warn" title={blocked}>The item no longer exists, so you can only decline this request.</Note>;
  return (
    <Card className="grid grid-cols-[minmax(0,1fr)] gap-2.5 border-l-3 border-l-primary px-3.5 py-3">
      <h2 className="font-semibold">What happens when {page.can_decide ? "you approve" : "it is approved"}</h2>
      {approve.map((s) => <p key={s} className="wrap-anywhere">{s}</p>)}
      {warning && <p className="flex items-start gap-1.5"><TriangleAlert aria-hidden className="mt-0.5 size-3.5 shrink-0 text-warn" />{warning}</p>}
      <Look page={page} />
    </Card>
  );
}

/** The way to the thing itself, in a tab of its own so that the answer stays open. */
function Look({ page: { type, request: r, facts } }: { page: Page }) {
  if (type === "form") return <LookAtForm script={r.script_id} version={r.version} />;
  const way = ((): [string, string] | null => {
    if (type === "site_release") return [`/sites/${encodeURIComponent(r.site_name ?? "")}/releases/${r.version}`, `Preview release ${r.version}`];
    if (type === "handler_version") return [`/automations/${encodeURIComponent(r.script_id)}`, "View script"];
    if (type === "site_public" || type === "site_application") return [`/sites/${encodeURIComponent(r.site_name ?? "")}`, "Preview site"];
    return null;
  })();
  if (way) return <Out href={inBase(way[0])}>{way[1]}</Out>;
  if (type === "site_redirect" && /^https?:\/\//.test(facts.to ?? "")) return <Out href={facts.to!}>Open the other website</Out>;
  return null;
}

const Out = ({ href, children }: { href: string; children: ReactNode }) => (
  <Button asChild variant="outline" className="justify-self-start"><a href={href} target="_blank" rel="noopener noreferrer"><Eye aria-hidden />{children}<span className="sr-only"> (opens in a new tab)</span></a></Button>
);

/** The form as people would see it. What is typed there is sent to nobody. */
function LookAtForm({ script, version }: { script: string; version: number }) {
  const open = useOpenFormPreview(script);
  if (open.data) return <Out href={open.data.url}>Open form</Out>;
  const show = () => open.mutate({ version }, {
    onSuccess: ({ url }) => { window.open(url, "_blank", "noopener,noreferrer"); },
    onError: (e) => toast({ text: `The form could not be opened. ${e.message}` }),
  });
  return <Button type="button" variant="outline" className="justify-self-start" busy={open.isPending && "Opening…"} onClick={show}><Eye aria-hidden />Preview form</Button>;
}
