import { useMemo } from "react";
import { CircleCheck } from "lucide-react";

import { useAssetList, type AssetRow } from "@/api/portal/hooks/assetList";
import { termFilters, useTermAddress, type OldNames } from "@/components/attributes/termList";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { ListPage, type ListColumn } from "@/components/ui/list";
import { When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import type { ListState } from "@/lib/list";
import { toast } from "@/lib/toast";
import { sayDate } from "@/lib/values";
import { ASSETS } from "../list/doing";
import { assetColumns, assetFilters } from "../list/columns";
import { useAssetRows } from "../list/useAssetRows";
import { AssetsFrame, type PageProps } from "../parts/AssetsFrame";
import { useEveryone, WhoseSwitch } from "./whose";

const OLD: OldNames = { days: (v) => ["unopened", `${v}d`] };

const PERIODS = [
  { value: "30d", text: "30 days", none: "Nothing unused in the last 30 days" },
  { value: "90d", text: "90 days", none: "Nothing unused in the last 90 days" },
  { value: "180d", text: "180 days", none: "Nothing unused in the last 180 days" },
  { value: "never", text: "Never opened", none: "Every asset has been opened" },
];
const START = PERIODS[1]!;

const periodOf = ({ filters }: ListState) => PERIODS.find((p) => p.value === filters.unopened?.[0]) ?? START;

// By their opens the ones nobody ever opened come first. By the date they come last.
const LEAST_USED = { key: "opens", dir: "asc" } as const;

/** The list as it is asked: the period and the order are always said. */
const inPeriod = (state: ListState): ListState => ({ ...state, sort: state.sort ?? (state.q.trim() ? null : LEAST_USED), filters: { ...state.filters, unopened: [periodOf(state).value] } });

const lastOpened: ListColumn<AssetRow> = {
  id: "last_opened",
  label: "Last opened",
  text: (a) => (a.last_opened ? sayDate(new Date(a.last_opened)) : "Never"),
  cell: (a) => (a.last_opened ? <When at={a.last_opened} /> : <span className="text-muted-foreground">Never</span>),
  width: 110,
  order: "time",
};
const opens: ListColumn<AssetRow> = { id: "opens", label: "Views", text: (a) => String(a.opens ?? 0), width: 72, order: "amount", number: true };

/** Assets that nobody has opened lately, to share, mark as outdated or delete (#3355). */
export function UnusedPage({ currentPath, onNavigate }: PageProps) {
  const [asked, onState, open] = useTermAddress(currentPath, onNavigate, OLD);
  const state = useMemo(() => inPeriod(asked), [asked]);
  const whose = useEveryone(currentPath, onNavigate);
  const path = whose.everyone ? "/unused/list?everyone=true" : "/unused/list";
  const list = useAssetList(state, path);
  const { data } = list.query;
  const rows = useAssetRows({
    list, state, open, path, onNavigate,
    admin: whose.everyone,
    tidies: true,
    toAsset: (a) => `/assets/${encodeURIComponent(a.id)}`,
    factsOf: (a) => [a.last_opened ? <span key="opened">Opened <When at={a.last_opened} /></span> : "Never opened", formatBytes(a.size_bytes)],
  });
  const columns = useMemo(() => {
    const c = assetColumns(list.nameOf);
    const shown = (column: ListColumn<AssetRow>): ListColumn<AssetRow> => ({ ...column, hidden: false });
    const hidden = (column: ListColumn<AssetRow>): ListColumn<AssetRow> => ({ ...column, hidden: true });
    return [...(whose.everyone ? [c.owner!] : []), lastOpened, opens, shown(c.size!), c.kind!, c.status!, shown(c.created!), hidden(c.updated!), hidden(c.access!), hidden(c.tags!), c.collections!, c.project!];
  }, [list.nameOf, whose.everyone]);
  const period = periodOf(state);
  // Something that is not in the list any more must not be deleted with the rest.
  const change = (go: () => void) => {
    if (rows.selection.ids.size) {
      rows.selection.onChange(new Set());
      toast({ text: "The selection was cleared because the list changed." });
    }
    go();
  };
  const since = data?.opens_counted_since;
  return (
    <AssetsFrame tab="unused" onNavigate={onNavigate}>
      <ListPage
        {...list}
        rows={rows.rows}
        total={rows.total}
        title="Unused assets"
        within="bar"
        parts={(
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-semibold max-md:basis-full">Not opened for</span>
            <SegmentedControl
              label="Not opened for"
              value={period.value}
              onChange={(v) => change(() => onState({ ...state, page: 1, filters: { ...state.filters, unopened: v === START.value ? [] : [v] } }))}
              options={PERIODS.map((p) => ({ value: p.value, label: p.text, text: p.text }))}
            />
            <WhoseSwitch {...whose} onEveryone={(on) => change(() => whose.onEveryone(on))} />
          </div>
        )}
        partFilter="unopened"
        nouns={ASSETS}
        icon={CircleCheck}
        state={state}
        onState={onState}
        startSort={LEAST_USED}
        columns={columns}
        rowOf={rows.rowOf}
        open={open.id}
        filters={[...assetFilters(list.choices, { known: data !== undefined }).filter((f) => !["unopened", "owner"].includes(f.id) || (whose.everyone && f.id === "owner")), ...termFilters(state.filters)]}
        searchLabel="Search unused assets"
        selection={rows.selection}
        notes={(
          <>
            {data && data.total > 0 && (
              <p className="text-muted-foreground">
                {data.size_bytes !== undefined && `Total size: ${formatBytes(data.size_bytes)}. `}
                {since ? `Views are counted since ${sayDate(new Date(since))}. “Never” means not opened since then.` : "The start date of view counting is unknown."}
              </p>
            )}
            {rows.left}
          </>
        )}
        emptyTitle={period.none}
        empty={period.value === "30d" ? "Every asset was opened in this period." : "Select a shorter period to see more."}
      />
      {rows.windows}
    </AssetsFrame>
  );
}
