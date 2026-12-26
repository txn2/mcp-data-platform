import * as React from "react";
import { ClipboardCopy, Mail, Send } from "lucide-react";

import type { DeliveriesAnswer, Delivery, DeliveryPage, DeliveryReason, useDelivery } from "@/api/admin/hooks/deliveries";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { TextBox } from "@/components/ui/document-parts";
import { openHere } from "@/components/ui/list-name";
import { ListSheet } from "@/components/ui/list-sheet";
import { Note } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { Fact, Facts, ItemLink, When, Who } from "@/components/ui/values";
import { formatCount } from "@/lib/chart";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { userPage } from "@/lib/peopleWords";
import { plural } from "@/lib/values";
import { aboutPath, helpPath, STATUS } from "./words";

type Go = (path: string) => void;
type Mail = DeliveriesAnswer["mail_server"];

const byEmail = (d: Delivery) => Boolean(d.to);

function titleOf(item: Delivery | undefined, name: string | undefined) {
  const to = item?.to ? (name ?? item.to) : item?.channel;
  return to ? `Message to ${to}` : "Message";
}

const sayTries = ({ status, tries }: Delivery) => (status === "failed" && tries > 0 ? `after ${plural(tries, "try", "tries")}` : undefined);

/** One message to a person or a channel, whole, beside the list. */
export function MessageSheet({ item, id, answer, onAgain: retry, onSend, onNavigate, ...sheet }: ReturnType<typeof useDelivery> & {
  id: string;
  answer: DeliveriesAnswer;
  onSend: (item: Delivery) => void;
  onNavigate: Go;
}) {
  const name = useName(item?.to ?? "");
  return (
    <ListSheet {...sheet} onAgain={retry} id={id} icon={Mail} title={titleOf(item, name)} name={item?.subject} what="This message">
      {item && (
        <>
          <div className="grid gap-1.5">
            <h3 className="text-base font-semibold wrap-anywhere">{item.subject}</h3>
            <Status word={STATUS[item.status].word} tone={STATUS[item.status].tone} why={sayTries(item)} />
          </div>
          <Happened item={item} answer={answer} onSend={() => onSend(item)} onNavigate={onNavigate} />
          <About item={item} mostTries={answer.most_tries} onNavigate={onNavigate} />
          <p className="text-muted-foreground">{byEmail(item) ? "The message text is not shown because it is a direct message." : "The message text is not shown."}</p>
        </>
      )}
    </ListSheet>
  );
}

type Part = { item: DeliveryPage; answer: DeliveriesAnswer; onSend: () => void; onNavigate: Go };

function Happened(props: Part) {
  const { item, answer } = props;
  if (item.status === "failed") return <Failed {...props} />;
  if (item.status === "pending") return <Waiting item={item} mail={answer.mail_server} mostTries={answer.most_tries} />;
  if (item.status === "sending") return <p>{STATUS.sending.help}.</p>;
  if (!byEmail(item)) return <p>The channel accepted the message.</p>;
  return <p>The mail server accepted the email. The platform cannot check whether it reached the mailbox. If it did not arrive, ask the person to check the spam folder, then contact your email administrator.</p>;
}

/** What the mail server or the service said, for whoever repairs it. */
function Said({ error }: { error: string }) {
  const [open, setOpen] = React.useState(false);
  return (
    <>
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="link" className="px-0" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide error details" : "Show error details"}</Button>
        <Button type="button" variant="link" className="px-0" onClick={() => copyText(error, "The reason")}><ClipboardCopy aria-hidden />Copy reason</Button>
      </div>
      {open && <TextBox label="Show error details"><span className="font-mono text-code">{error}</span></TextBox>}
    </>
  );
}

const helpOf = (item: Delivery, reasons: DeliveryReason[]) => reasons.find((r) => r.value === item.reason);

function Failed({ item, answer, onSend, onNavigate }: Part) {
  const reason = helpOf(item, answer.reasons);
  const help = reason && helpPath(reason, item);
  return (
    <div className="grid gap-3">
      <Note tone="error" title={`${item.reason_name || "The reason was not recorded"}.`}>{reason?.help}</Note>
      {item.why_not && <p>This message cannot be sent again: {item.why_not}</p>}
      <div className="flex flex-wrap gap-2">
        {item.can_resend && <Button type="button" onClick={onSend}><Send aria-hidden />Send again…</Button>}
        {help && <Button type="button" variant="outline" onClick={() => onNavigate(help.path)}>{help.label}</Button>}
      </div>
      {item.error && <Said error={item.error} />}
      {byEmail(item) && <p className="text-muted-foreground">{item.has_account ? "The message is also in the Inbox of the person." : "This address has no account, so the message was sent only by email."}</p>}
    </div>
  );
}

function Waiting({ item, mail, mostTries }: { item: Delivery; mail: Mail; mostTries: number }) {
  const left = mostTries - item.tries;
  return (
    <div className="grid gap-2">
      {byEmail(item) && mail !== "ready" && <p>The email is waiting because no mail server is configured. It is discarded after 7 days.</p>}
      {item.reason_name && <p>The last attempt failed: {item.reason_name}. There {left === 1 ? "is 1 attempt" : `are ${formatCount(left)} attempts`} left.</p>}
      {item.digest && <p>This person receives this type of email once a day.</p>}
      {!item.reason_name && !item.digest && mail === "ready" && <p>The message is sent at the scheduled time.</p>}
      {item.error && <Said error={item.error} />}
    </div>
  );
}

const MISSING = "deleted" as const;

function Subject({ about, onNavigate }: { about: NonNullable<DeliveryPage["about"]>; onNavigate: Go }) {
  if (about.gone) return about.name ? <ItemLink name={about.name} href="" state={MISSING} /> : <span className="text-muted-foreground">An item that was deleted</span>;
  const path = aboutPath(about);
  const name = about.name || "Open item";
  return path ? <ItemLink name={name} href={inBase(path)} onOpen={() => onNavigate(path)} /> : <bdi>{name}</bdi>;
}

function Person({ email, linked, onNavigate }: { email: string; linked: boolean; onNavigate: Go }) {
  const name = useName(email);
  const who = <Who name={name} email={email} showEmail />;
  if (!linked) return who;
  const path = userPage(email);
  return <a href={inBase(path)} onClick={openHere(() => onNavigate(path))} className="inline-flex max-w-full rounded-sm outline-none hover:underline max-md:min-h-11 max-md:items-center focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">{who}</a>;
}

function Times({ item }: { item: Delivery }) {
  return (
    <>
      <Fact label="Created"><When at={item.created_at} /></Fact>
      {item.next_at && <Fact label={item.digest ? "Scheduled for" : "Next attempt"}><When at={item.next_at} /></Fact>}
      {item.resent_at && <Fact label="Sent again"><When at={item.resent_at} /></Fact>}
      {item.sent_at && <Fact label="Sent"><When at={item.sent_at} /></Fact>}
    </>
  );
}

function About({ item, mostTries, onNavigate }: { item: DeliveryPage; mostTries: number; onNavigate: Go }) {
  const { to, sent_to: other, channel, from, about, repeats } = item;
  return (
    <Facts>
      {to && <Fact label="To"><Person email={to} linked={item.has_account} onNavigate={onNavigate} /></Fact>}
      {other && other !== to && <Fact label="Email address"><bdi>{other}</bdi></Fact>}
      {channel && <Fact label="Channel"><bdi>{channel}</bdi></Fact>}
      <Fact label="Type">{item.kind_name}</Fact>
      {from && <Fact label="From"><Person email={from} linked={false} onNavigate={onNavigate} /></Fact>}
      {about && <Fact label="Related item"><Subject about={about} onNavigate={onNavigate} /></Fact>}
      <Times item={item} />
      <Fact label="Attempts">{formatCount(item.tries)} of {formatCount(mostTries)}</Fact>
      {repeats !== undefined && repeats > 0 && (
        <Fact label="Repeats">
          {plural(repeats, "repeat was", "repeats were")} not sent before this one
          <p className="text-xs text-muted-foreground">A channel does not post the same alert again within a set period. The next message includes the number of repeats that were not sent.</p>
        </Fact>
      )}
    </Facts>
  );
}
