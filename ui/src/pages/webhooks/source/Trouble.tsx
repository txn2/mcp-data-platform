import type { ReactNode } from "react";

import { useRemind, type SourcePage } from "@/api/admin/hooks/webhookList";
import type { WebhookSourceDetail } from "@/api/admin/types";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { toast } from "@/lib/toast";
import { plural, sayCount, sayDateAndHour, sayWhen } from "@/lib/values";
import { isOutbox, outcomeWords, sayMinutes, since, sourceAt, whileOff } from "../words";
import { Folded, Row } from "./parts";

interface Props {
  source: SourcePage;
  detail?: WebhookSourceDetail;
  /** Why it could not be turned on a moment ago. */
  refused: string;
  turningOn: boolean;
  onTurnOn: () => void;
  go: (path: string) => void;
}

/** The hour in which a person can be reminded only once. */
const HOUR = 3_600_000;

/** A mailbox whose password one other person has. */
function Waits({ source, who, go }: { source: SourcePage; who: string; go: Props["go"] }) {
  const name = useName(who) ?? who;
  const remind = useRemind(source.name);
  const done = source.reminded_at !== null && Date.now() - Date.parse(source.reminded_at) < HOUR;
  const run = () => remind.mutate(undefined, {
    onSuccess: () => toast({ text: `${name} gets a message in the portal and by email` }),
    onError: (e) => toast({ text: `The reminder was not sent: ${e.message}` }),
  });
  return (
    <Note tone="warn" title={`${name} has to enter the password of the mailbox.`}>
      <p>{name} finds the field on their Profile page. You can turn the source on after that.</p>
      {source.reminded_at && <p>Last reminded {sayWhen(new Date(source.reminded_at))}.</p>}
      <Row>
        <Button type="button" variant="outline" disabled={done} busy={remind.isPending && "Sending…"} onClick={run}>{done ? "Reminded" : `Remind ${name}`}</Button>
        <Button type="button" variant="link" onClick={() => go(`${sourceAt(source.name, "edit")}?at=password`)}>Choose someone else</Button>
      </Row>
    </Note>
  );
}

function PasswordThere({ by, at, children }: { by?: string; at?: string; children: ReactNode }) {
  const name = useName(by) ?? by;
  return <Note title="The password is there."><p>{name ? `${name} entered it` : "It was entered"}{at ? ` ${sayWhen(new Date(at))}` : ""}. Now you can turn the source on.</p>{children}</Note>;
}

function Off({ source, detail, turningOn, onTurnOn }: Props) {
  const auth = detail?.source.auth;
  const on = <Button type="button" variant="outline" className="mt-1.5" busy={turningOn && "Turning on…"} onClick={onTurnOn}>Turn on</Button>;
  // It was never on: the one who has the password was waited for.
  if (auth?.secret_setter && auth.secret_set && !source.last_event_at) return <PasswordThere by={auth.secret_set_by} at={auth.secret_set_at}>{on}</PasswordThere>;
  return <Note title="It is turned off."><p>{whileOff(source)}</p>{on}</Note>;
}

/** What is lost while the database or the mailbox cannot be read. */
function sayMeanwhile({ kind, what }: SourcePage): string {
  if (kind === "imap") return "The messages stay in the mailbox. Nothing is lost.";
  return isOutbox(what) ? "New events wait in the table. Nothing is lost." : "Notifications that are sent now are lost.";
}

function CannotRead({ source, detail, go }: Pick<Props, "source" | "detail" | "go">) {
  const connection = detail?.source.config.postgres?.connection;
  const error = source.problem?.note;
  return (
    <Note tone="error" title={source.kind === "imap" ? "The mailbox cannot be read." : "Not connected to the database."}>
      <p>{sayMeanwhile(source)} The portal tries again by itself.{connection && ` Test the connection ${connection} to see what is wrong.`}</p>
      {error && <p className="text-code wrap-anywhere">{error}</p>}
      {connection
        ? <Button type="button" variant="outline" className="mt-1.5" onClick={() => go(`/admin/connections/appdb/${encodeURIComponent(connection)}`)}>Open the connection</Button>
        : <Button type="button" variant="outline" className="mt-1.5" onClick={() => go(`${sourceAt(source.name, "edit")}?at=password`)}>Check the mailbox in Edit</Button>}
    </Note>
  );
}

function AllRefused({ source }: { source: SourcePage }) {
  const most = source.refused_most;
  const words = most && outcomeWords(most, source.kind);
  const n = source.refused_24h;
  return (
    <Note tone="warn" title={`Nothing arrives: ${n === 1 ? "the only request of the last 24 hours was" : `all ${sayCount(n)} requests of the last 24 hours were`} refused.`}>
      {words && <p>{words.title} is the most frequent reason. {words.todo}</p>}
    </Note>
  );
}

function Problem({ source, detail, go }: Pick<Props, "source" | "detail" | "go">) {
  switch (source.problem?.kind) {
    case "cannot_read": return <CannotRead source={source} detail={detail} go={go} />;
    case "files_not_made": {
      const n = source.problem.count ?? 1;
      return (
        <Note tone="warn" title={`${plural(n, "file")} of events ${n === 1 ? "is" : "are"} not made yet.`}>
          <p>Nothing is lost: the events can be queried, and the portal tries again by itself.</p>
          {source.problem.note && <Folded show="Show the error" hide="Hide the error" label="The error">{source.problem.note}</Folded>}
        </Note>
      );
    }
    case "all_refused": return <AllRefused source={source} />;
    case "silent_too_long": return (
      <Note tone="warn" title={`No event for ${since(source.last_event_at ?? source.created_at)}.`}>
        <p>People were told, because it is longer than {sayMinutes(source.silent_after_minutes)}. If a sender stops, the portal gets no error.</p>
      </Note>
    );
    default: return null;
  }
}

/** What is wrong with a source or waits for somebody, before everything else, with what to do. */
export function Trouble(props: Props) {
  const { source, detail, refused, go } = props;
  const until = detail?.source.auth.previous_secret_until;
  const old = until && Date.parse(until) > Date.now();
  return (
    <>
      {refused && <Note tone="error" title="It was not turned on.">{refused}</Note>}
      {!source.enabled && source.waits_for ? <Waits source={source} who={source.waits_for} go={go} /> : !source.enabled && <Off {...props} />}
      <Problem source={source} detail={detail} go={go} />
      {old && <Note title={`The old secret works until ${sayDateAndHour(new Date(until))}.`}>Change it at the sender before then.</Note>}
    </>
  );
}
