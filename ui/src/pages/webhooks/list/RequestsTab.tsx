import { Webhook } from "lucide-react";

import { findSources, useSourceTotal, type ListedSource } from "@/api/admin/hooks/webhookList";
import { KEPT_DAYS, useWebhookNumbers, useWebhookNumbersBefore } from "@/api/admin/hooks/webhookNumbers";
import { TimeRangeControl } from "@/components/ui/chart-range";
import { Picker } from "@/components/ui/picker";
import { Say } from "@/components/ui/say";
import type { TimeRange } from "@/lib/chartTime";
import type { PickItem, PickSource } from "@/lib/picker";
import { Numbers, type Shape } from "@/pages/dashboard/Numbers";
import { KINDS, stateLabel, whatOf } from "../words";
import { refusedOf, type Place } from "./address";
import { Counts } from "./CountCharts";

export const RANGES = ["1h", "24h", "7d"] as const;

export const COUNTS_SHAPE: Shape = {
  figures: ["Accepted", "Refused", "Could not be saved", "Answered within"],
  rows: [{ titles: ["What came in", "How long the sender waited"], height: 250 }, { titles: ["Why it was refused or not saved", "Accepted by source"], height: 220 }],
};

export const Time = ({ value, onChange, compared }: { value: TimeRange; onChange: (range: TimeRange) => void; compared?: string }) => (
  <TimeRangeControl ranges={RANGES} value={value} longest={KEPT_DAYS} keeps={KEPT_DAYS} compared={compared} onChange={onChange} />
);

const itemOf = (s: ListedSource): PickItem => ({ id: s.name, name: s.name, detail: `${whatOf(s)}. ${stateLabel(s.state)}`, icon: KINDS[s.kind].icon });

const SOURCES: PickSource = {
  word: ["source", "sources"],
  placeholder: "Search sources",
  search: async (text, signal) => {
    const { items, total } = await findSources(text, signal);
    return { items: items.map(itemOf), total };
  },
};

/** The source that the numbers are of. Without one they are of all of them. */
const Of = ({ source, onSource }: { source: string; onSource: (source: string) => void }) => (
  <div className="w-full md:w-72">
    <Picker label="Source" source={SOURCES} empty="All sources" value={source ? [source] : []} known={source ? [{ id: source, name: source }] : []} onChange={([name = ""]) => onSource(name)} />
  </div>
);

export const NoSources = ({ title, children, action }: { title: string; children: string; action: React.ReactNode }) => (
  <Say icon={Webhook} title={title} actions={action}>{children}</Say>
);

/** What came in, over a time (#3490). */
export function RequestsTab({ place, show, go, action }: { place: Place; show: (place: Partial<Place>) => void; go: (path: string) => void; action: React.ReactNode }) {
  const { range, source } = place;
  const read = useWebhookNumbers(range, source);
  const before = useWebhookNumbersBefore(range, source);
  const { data: total } = useSourceTotal();
  if (total === 0) return <NoSources title="Nothing can come in yet" action={action}>There is no source. Make one first.</NoSources>;
  return (
    <>
      <div className="flex flex-wrap items-start gap-3">
        {total !== 1 && <Of source={source} onSource={(name) => show({ source: name })} />}
        <Time value={range} compared={before.data === null ? "Not compared. The numbers go back 14 days" : undefined} onChange={(next) => show({ range: next })} />
      </div>
      <Numbers read={read} what="The requests" shape={COUNTS_SHAPE} still="The sources go on receiving.">
        {(data) => <Counts data={data} before={before} range={range} source={source} onSource={(name) => show({ source: name })} onRefused={(outcome) => go(refusedOf(source, range, outcome))} />}
      </Numbers>
    </>
  );
}
