import * as React from "react";
import { Send } from "lucide-react";

import { useBatch, type Batch, type DeliveriesAnswer, type DeliveryReason } from "@/api/admin/hooks/deliveries";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { formatCount } from "@/lib/chart";
import { plural, sayDateAndHour } from "@/lib/values";
import { helpPath } from "./words";

type Go = (path: string) => void;

/** From how many failures with one reason a card speaks for them. */
const MANY = 5;
const when = (at: string) => sayDateAndHour(new Date(at));
const lower = (text: string) => text.charAt(0).toLowerCase() + text.slice(1);

function Card({ tone, title, actions, children }: { tone?: "warn"; title: string; actions: React.ReactNode; children: React.ReactNode }) {
  return (
    <Note tone={tone} title={title}>
      <p>{children}</p>
      <div className="mt-2 flex flex-wrap gap-2">{actions}</div>
    </Note>
  );
}

const isMoving = ({ sending, waiting, retrying }: Batch) => sending > 0 || waiting > retrying;

function sayBatch(b: Batch, mostTries: number): [title: string, says: string] {
  if (isMoving(b)) return [`${plural(b.total, "message is", "messages are")} being sent again`, "This can take a moment. You can leave this page."];
  if (b.waiting > 0) return [`${plural(b.waiting, "message is waiting", "messages are waiting")} for the next attempt`, `${b.sent > 0 ? `${formatCount(b.sent)} sent. ` : ""}Up to ${mostTries} attempts are made for each message.`];
  if (b.sent === 0) return [`${plural(b.failed, "message", "messages")} failed again`, "See the list for the reasons."];
  return [`${plural(b.sent, "message was", "messages were")} sent again`, b.failed > 0 ? `${plural(b.failed, "message", "messages")} failed again. See the list for the reasons.` : "The mail server or channel accepted the messages."];
}

/** What came of the messages that were sent again together. */
export function BatchNote({ batch, mostTries, onWaiting, onHide }: { batch: string; mostTries: number; onWaiting: () => void; onHide: () => void }) {
  const { data, isError, refetch } = useBatch(batch);
  const hide = <Button type="button" variant="outline" onClick={onHide}>Dismiss</Button>;
  if (isError) return <Card tone="warn" title="The status of these messages is unknown" actions={<><Button type="button" variant="outline" onClick={() => void refetch()}>Try again</Button>{hide}</>}>They may no longer be in the history.</Card>;
  if (!data) return null;
  const [title, says] = sayBatch(data, mostTries);
  return (
    <Card tone={data.failed > 0 ? "warn" : undefined} title={title} actions={<>{data.waiting > 0 && <Button type="button" variant="outline" onClick={onWaiting}>View waiting messages</Button>}{hide}</>}>
      <span role="status">{says}</span>
    </Card>
  );
}

function NoServer({ off, onNavigate }: { off: boolean; onNavigate: Go }) {
  return (
    <Card tone="warn" title={off ? "Email is turned off, so emails are not sent" : "No mail server is configured, so emails are not sent"} actions={<Button type="button" variant="outline" onClick={() => onNavigate("/admin/settings/email")}>Open email settings</Button>}>
      Emails that wait longer than 7 days are discarded. People with an account can still find them in their Inbox.
    </Card>
  );
}

interface CauseProps {
  /** The reason that the list shows now. */
  why?: string;
  onShow: (reason: string) => void;
  onSend: (reason: DeliveryReason) => void;
  onNavigate: Go;
}

function Cause({ reason, why, onShow, onSend, onNavigate }: CauseProps & { reason: DeliveryReason }) {
  const help = helpPath(reason);
  return (
    <Card
      tone="warn"
      title={`${plural(reason.count, "message was", "messages were")} not sent for the same reason: ${lower(reason.name)}`}
      actions={
        <>
          {help && <Button type="button" variant="outline" onClick={() => onNavigate(help.path)}>{help.label}</Button>}
          {why !== reason.value && <Button type="button" variant="outline" onClick={() => onShow(reason.value)}>View messages</Button>}
          {reason.value !== GONE && <Button type="button" variant="outline" onClick={() => onSend(reason)}><Send aria-hidden />Send again…</Button>}
        </>
      }
    >
      First: {when(reason.first_at)}. Latest: {when(reason.newest_at)}. {reason.help}
    </Card>
  );
}

/** Nothing takes the messages of a channel that was deleted. */
const GONE = "channel_gone";

/** That emails wait for a server, and that many failed for one reason. */
export function Trouble({ answer: { mail_server: mail, reasons }, ...rest }: CauseProps & { answer: DeliveriesAnswer }) {
  const many = reasons.find((r) => r.count >= MANY);
  return (
    <>
      {mail !== "ready" && <NoServer off={mail === "off"} onNavigate={rest.onNavigate} />}
      {many && <Cause {...rest} reason={many} />}
    </>
  );
}
