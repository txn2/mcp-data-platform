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
  if (isMoving(b)) return [`${plural(b.total, "message is", "messages are")} being sent again`, "This takes a moment. You can leave this page."];
  if (b.waiting > 0) return [`${plural(b.waiting, "message waits", "messages wait")} for the next try`, `${b.sent > 0 ? `${formatCount(b.sent)} sent. ` : ""}Each is tried up to ${mostTries} times.`];
  if (b.sent === 0) return [`${plural(b.failed, "message", "messages")} failed again`, "The list says why."];
  return [`${plural(b.sent, "message was", "messages were")} sent again`, b.failed > 0 ? `${plural(b.failed, "message", "messages")} failed again. The list says why.` : "The mail server, or the service of the channel, took them."];
}

/** What came of the messages that were sent again together. */
export function BatchNote({ batch, mostTries, onWaiting, onHide }: { batch: string; mostTries: number; onWaiting: () => void; onHide: () => void }) {
  const { data, isError, refetch } = useBatch(batch);
  const hide = <Button type="button" variant="outline" onClick={onHide}>Hide this</Button>;
  if (isError) return <Card tone="warn" title="It is not known what came of these messages" actions={<><Button type="button" variant="outline" onClick={() => void refetch()}>Try again</Button>{hide}</>}>They may be removed from the history already.</Card>;
  if (!data) return null;
  const [title, says] = sayBatch(data, mostTries);
  return (
    <Card tone={data.failed > 0 ? "warn" : undefined} title={title} actions={<>{data.waiting > 0 && <Button type="button" variant="outline" onClick={onWaiting}>Show what waits</Button>}{hide}</>}>
      <span role="status">{says}</span>
    </Card>
  );
}

function NoServer({ off, onNavigate }: { off: boolean; onNavigate: Go }) {
  return (
    <Card tone="warn" title={off ? "Email is turned off, so emails wait" : "No mail server is set up, so emails wait"} actions={<Button type="button" variant="outline" onClick={() => onNavigate("/admin/settings/email")}>Open the email settings</Button>}>
      An email that waits for 7 days is not sent any more. People with an account still find it in their Inbox.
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
          {why !== reason.value && <Button type="button" variant="outline" onClick={() => onShow(reason.value)}>Show them</Button>}
          {reason.value !== GONE && <Button type="button" variant="outline" onClick={() => onSend(reason)}><Send aria-hidden />Send them again…</Button>}
        </>
      }
    >
      The first {when(reason.first_at)}, the newest {when(reason.newest_at)}. {reason.help}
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
