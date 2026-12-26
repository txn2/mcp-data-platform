import { useEffect, useRef, type ReactNode } from "react";

import { useCarryOut, useRequestPage, type FirstAnswer, type RequestPage, type RequestType } from "@/api/portal/hooks/requests";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { CopyLine } from "@/components/ui/code";
import { openHere } from "@/components/ui/list-name";
import { Note } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import type { Settled } from "./DecideSheet";
import { requestPath, STATUS } from "./words";

type Navigate = (path: string) => void;

const Box = ({ title, children }: { title: ReactNode; children: ReactNode }) => (
  <Card className="grid grid-cols-[minmax(0,1fr)] gap-2.5 px-3.5 py-3">{title}{children}</Card>
);
const Head = ({ children }: { children: ReactNode }) => <h2 className="font-semibold">{children}</h2>;
const Quiet = ({ children }: { children: ReactNode }) => <p className="text-xs text-muted-foreground">{children}</p>;

/** What the reader can do about a request that waits. */
export function Waits({ page, mine, who, decide, onWithdraw }: { page: RequestPage; mine: boolean; who: string; decide: ReactNode; onWithdraw: () => void }) {
  const { can_decide, can_withdraw } = page;
  const withdraw = can_withdraw && <Button type="button" variant={can_decide ? "link" : "outline"} className={can_decide ? "-ml-1 justify-self-start px-1" : "justify-self-start"} onClick={onWithdraw}>Withdraw…</Button>;
  if (can_decide) {
    return (
      <Box title={<Head>{mine ? "This is your own request" : "Your decision"}</Head>}>
        <p>{sayDeciding(page, mine, who)}</p>
        {/* On a phone they stand at the bottom of the screen. */}
        <div className="flex flex-wrap gap-2 *:flex-1 max-md:hidden">{decide}</div>
        {withdraw}
      </Box>
    );
  }
  return (
    <Box title={<Head>Waiting for a decision</Head>}>
      <p>{sayDeciders(page)} can decide. {mine && "You will be notified of the decision."}</p>
      {withdraw}
      {mine && !can_withdraw && <Quiet>To cancel it, ask an administrator to decline it.</Quiet>}
    </Box>
  );
}

function sayDeciding({ words }: RequestPage, mine: boolean, who: string): string {
  if (words.blocked) return "This request can only be declined.";
  return mine ? "As an administrator you can approve your own request. The history shows that you requested and approved it." : `${who} will be notified of your decision and will see your name.`;
}

const sayDeciders = ({ request }: RequestPage) => ((request.approvers ?? []).length > 0 ? "The people named below, and any administrator," : "Any administrator");

interface DecidedProps {
  page: RequestPage;
  mine: boolean;
  /** What came of the reader's own answer, a moment ago. */
  settled: Settled | null;
  next?: string;
  onNavigate: Navigate;
}

/** What was decided, what followed, and what the reader can do next. */
export function Decided({ page, mine, settled, next, onNavigate }: DecidedProps) {
  const title = useRef<HTMLHeadingElement>(null);
  const fresh = settled !== null;
  // The buttons that were pressed are gone: the cursor goes to the answer.
  useEffect(() => {
    if (fresh) title.current?.focus();
  }, [fresh]);
  return (
    <Box title={<h2 ref={title} tabIndex={-1} className="font-semibold outline-none"><Status word={STATUS[page.status].word} /></h2>}>
      {settled?.first && <Faster first={settled.first} kept={settled.kept} />}
      <DecidedBy page={page} just={settled?.page !== undefined} />
      <Answer page={page} />
      {page.words.outcome && <p>{page.words.outcome}</p>}
      {mine && isAllowed(page) && <DoIt page={page} main={!fresh} onNavigate={onNavigate} />}
      {fresh && <Onward next={next} onNavigate={onNavigate} />}
    </Box>
  );
}

/** What the person who decided wrote with it. */
function Answer({ page }: { page: RequestPage }) {
  const note = page.request.decision_comment;
  if (note) return <blockquote className="border-l-3 pl-3 whitespace-pre-wrap wrap-anywhere text-soft-foreground">{note}</blockquote>;
  return page.status === "denied" ? <Quiet>No reason was given.</Quiet> : null;
}

function Faster({ first, kept }: { first: FirstAnswer; kept: string }) {
  const by = useName(first.by) ?? first.by;
  return (
    <>
      <p><b>{by || "Someone else"} already decided.</b> Your decision was not saved.</p>
      {kept && <CopyLine title="Your note" text={kept} />}
    </>
  );
}

function DecidedBy({ page, just }: { page: RequestPage; just: boolean }) {
  const name = useName(page.decided_by) ?? page.decided_by;
  if (page.status === "expired") return <p>No one decided before the deadline.</p>;
  const both = page.status !== "withdrawn" && page.decided_by === page.requested_by;
  if (just) return <p>Just now, by you.{both && " You also made the request."}</p>;
  return <p>{name ? `By ${name}` : "Decided"}{page.closed_at && <>, <When at={page.closed_at} /></>}.{both && " The same person made the request."}</p>;
}

const isAllowed = (page: RequestPage) => page.status === "approved" && !page.facts.done;

const DO: Partial<Record<RequestType, string>> = {
  site_release: "Release now",
  site_public: "Make public now",
  site_redirect: "Turn on now",
  site_folder: "Change folder now",
  site_application: "Give access now",
};

/** A yes only allows it. The person who asked does it, here for a site, and on its page for an application. */
function DoIt({ page, main, onNavigate }: { page: RequestPage; main: boolean; onNavigate: Navigate }) {
  const carry = useCarryOut();
  const { site_name, application_id } = page.request;
  const variant = main ? "default" : "outline";
  if (page.type.startsWith("site_") && site_name) {
    return (
      <>
        {carry.isError && <Note tone="error"><b>This could not be completed.</b> {carry.error.message}</Note>}
        <Button type="button" variant={variant} className="justify-self-start" busy={carry.isPending && "Working…"} onClick={() => carry.mutate({ site: site_name, id: page.id }, { onSuccess: () => toast({ text: "Done" }) })}>{DO[page.type]}</Button>
        <Way to={`/sites/${encodeURIComponent(site_name)}`} onNavigate={onNavigate}>Open the site</Way>
      </>
    );
  }
  if (application_id) return <Button asChild variant={variant} className="justify-self-start"><Way to={`/applications/${encodeURIComponent(application_id)}`} onNavigate={onNavigate} plain>Open the application</Way></Button>;
  return null;
}

function Way({ to, onNavigate, plain = false, children, ...rest }: { to: string; onNavigate: Navigate; plain?: boolean; children: ReactNode }) {
  return <a {...rest} href={inBase(to)} onClick={openHere(() => onNavigate(to))} {...(plain ? {} : { className: "justify-self-start text-link hover:underline max-md:min-h-11" })}>{children}</a>;
}

/** After an answer: the next request that waits, or that there is none. */
function Onward({ next, onNavigate }: { next?: string; onNavigate: Navigate }) {
  if (next) return <NextOne id={next} onNavigate={onNavigate} />;
  return <p>No other requests are waiting for you. <Button type="button" variant="link" className="px-0" onClick={() => onNavigate("/approvals")}>Go to Approvals</Button></p>;
}

function NextOne({ id, onNavigate }: { id: string; onNavigate: Navigate }) {
  const next = useRequestPage(id).data;
  return (
    <Button type="button" className="h-auto min-h-control py-1.5 text-left whitespace-normal wrap-anywhere" onClick={() => onNavigate(requestPath(id))}>
      <span className="line-clamp-3 w-full">Next request{next && `: ${next.asks}`}</span>
    </Button>
  );
}
