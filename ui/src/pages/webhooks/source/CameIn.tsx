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
  if (kind === "http") return "Give the sender the address. The first event is shown here a few seconds after it arrives.";
  if (kind === "imap") return enabled ? "The first message of an allowed sender is shown here." : "The mailbox is read when the password is there and the source is turned on.";
  if (kind === "form") return "The first answer to the form is shown here.";
  return isOutbox(what) ? "The first row in the table is shown here." : "The first notification is shown here.";
};

/** Nothing ever came in: what has to happen first. */
export const NothingYet = ({ source }: { source: SourcePage }) => <Part title="What came in"><p>Nothing yet. {firstOne(source)}</p></Part>;

/** What this source received over a time, and what it refused. */
export function CameIn({ source, go }: { source: SourcePage; go: (path: string) => void }) {
  const [range, setRange] = useState<TimeRange>(USUAL);
  const read = useWebhookNumbers(range, source.name);
  const before = useWebhookNumbersBefore(range, source.name);
  return (
    <>
      <Time value={range} compared={before.data === null ? "Not compared. The numbers go back 14 days" : undefined} onChange={setRange} />
      <Numbers read={read} what="The numbers" shape={{ ...COUNTS_SHAPE, rows: COUNTS_SHAPE.rows.slice(0, 1) }} still="The source goes on receiving.">
        {(data) => <Counts data={data} before={before} range={range} source={source.name} kind={source.kind} onRefused={(outcome) => go(refusedOf(source.name, range, outcome))} />}
      </Numbers>
    </>
  );
}
