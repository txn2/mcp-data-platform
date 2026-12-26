import { useState } from "react";
import { Part } from "./parts";

import type { SourcePage } from "@/api/admin/hooks/webhookList";
import { useWebhookNumbers, useWebhookNumbersBefore } from "@/api/admin/hooks/webhookNumbers";
import type { TimeRange } from "@/lib/chartTime";
import { Numbers } from "@/pages/dashboard/Numbers";
import { refusedOf, USUAL } from "../list/address";
import { Counts } from "../list/CountCharts";
import { COUNTS_SHAPE, Time } from "../list/RequestsTab";
import { isOutbox } from "../words";

const firstOne = ({ kind, enabled, what }: SourcePage): string => {
  if (kind === "http") return "Enter the URL at the sender. The first event appears here a few seconds after it arrives.";
  if (kind === "imap") return enabled ? "The first message from an allowed sender appears here." : "The mailbox is checked after the password is entered and the source is turned on.";
  if (kind === "form") return "The first submission of the form appears here.";
  return isOutbox(what) ? "The first row in the table appears here." : "The first notification appears here.";
};

/** Nothing ever came in: what has to happen first. */
export const NothingYet = ({ source }: { source: SourcePage }) => <Part title="Received events"><p>No events yet. {firstOne(source)}</p></Part>;

/** What this source received over a time, and what it refused. */
export function CameIn({ source, go }: { source: SourcePage; go: (path: string) => void }) {
  const [range, setRange] = useState<TimeRange>(USUAL);
  const read = useWebhookNumbers(range, source.name);
  const before = useWebhookNumbersBefore(range, source.name);
  return (
    <>
      <Time value={range} compared={before.data === null ? "No comparison available. Data is kept for 14 days" : undefined} onChange={setRange} />
      <Numbers read={read} what="The numbers" shape={{ ...COUNTS_SHAPE, rows: COUNTS_SHAPE.rows.slice(0, 1) }} still="The source is not affected.">
        {(data) => <Counts data={data} before={before} range={range} source={source.name} kind={source.kind} onRefused={(outcome) => go(refusedOf(source.name, range, outcome))} />}
      </Numbers>
    </>
  );
}
