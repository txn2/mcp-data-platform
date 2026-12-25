import { useState } from "react";
import { Copy } from "lucide-react";

import type { RefusedLine, SourceKind } from "@/api/admin/hooks/webhookList";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Fact, Facts } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { plural, sayDateAndHour, sayHour } from "@/lib/values";
import { KINDS, outcomeWords } from "../words";

const FEW = 3;

/** "December 24, 3:10 PM to 3:14 PM" */
export function sayRun({ at, first_at: first }: Pick<RefusedLine, "at" | "first_at">): string {
  const [from, to] = [new Date(first), new Date(at)];
  if (sayDateAndHour(from) === sayDateAndHour(to)) return sayDateAndHour(to);
  return `${sayDateAndHour(from)} to ${from.toDateString() === to.toDateString() ? sayHour(to) : sayDateAndHour(to)}`;
}

/** Several refused at once are of one kind of thing: requests, messages, rows. */
export const sayUnits = (n: number, kind: SourceKind = "http"): string => plural(n, ...KINDS[kind].unit);

export const copyEventIds = ({ event_ids: ids }: RefusedLine): void => copyText(ids.join("\n"), ids.length === 1 ? "The event ID" : "The list of event IDs", ids.length === 1 ? "The event ID is copied" : `${ids.length} event IDs are copied`);

function Events({ ids }: { ids: string[] }) {
  const [all, setAll] = useState(false);
  if (ids.length === 0) return <span className="text-muted-foreground">It was refused before its events were read</span>;
  return (
    <>
      <ul>{(all ? ids : ids.slice(0, FEW)).map((id) => <li key={id} className="wrap-anywhere">{id}</li>)}</ul>
      {ids.length > FEW && <Button type="button" variant="link" className="px-0" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${ids.length}`}</Button>}
      <div><Button type="button" variant="link" className="px-0" onClick={() => copyText(ids.join("\n"), "The list of event IDs", ids.length === 1 ? "The event ID is copied" : `${ids.length} event IDs are copied`)}><Copy aria-hidden />{ids.length === 1 ? "Copy the event ID" : "Copy the event IDs"}</Button></div>
    </>
  );
}

const READS: Partial<Record<SourceKind, string>> = { imap: "None. The portal reads the mailbox itself", postgres: "None. The portal reads the database itself" };

/** One refusal, with what it means and what to do. Everything a sender wrote is shown as text. */
export function RefusedFacts({ line, kind }: { line: RefusedLine; kind?: SourceKind }) {
  const words = outcomeWords(line, kind);
  const reads = kind && READS[kind];
  const hash = line.request_hash;
  return (
    <>
      <p>{words.what}</p>
      <Note title="What to do:">{words.todo}</Note>
      <Facts>
        <Fact label="When">{sayRun(line)}</Fact>
        <Fact label="How many">{sayUnits(line.count, kind)}</Fact>
        <Fact label="Answer to the sender">{reads ?? words.answer}</Fact>
        <Fact label="Noted by the server"><span className="wrap-anywhere">{line.reason}</span></Fact>
        {!reads && <Fact label="Events"><Events ids={line.event_ids} /></Fact>}
        {hash && (
          <Fact label="Fingerprint of the content">
            <span className="text-code break-all">{hash}</span>
            <p className="text-xs text-muted-foreground">SHA-256. The content itself is not kept.</p>
            <Button type="button" variant="link" className="px-0" onClick={() => copyText(hash, "The fingerprint")}><Copy aria-hidden />Copy the fingerprint</Button>
          </Fact>
        )}
      </Facts>
    </>
  );
}
