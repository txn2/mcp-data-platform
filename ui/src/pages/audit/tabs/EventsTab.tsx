import { useState, useMemo, useCallback } from "react";
import { useAuditEvents, useAuditFilters, useToolTitleMap, type AuditEventsParams } from "@/api/admin/hooks";
import { LoadFailed } from "@/components/patterns/LoadFailed";
import { Pager } from "@/components/patterns/Pager";
import { EventDrawer } from "@/components/EventDrawer";
import type { AuditEvent, AuditSortColumn, SortOrder } from "@/api/admin/types";
import { EventFilters, dayEnd, dayStart, type EventFilterState } from "../events/EventFilters";
import { EventsTable } from "../events/EventsTable";
import { stepsIn } from "@/lib/stepsIn";
import { ExportNote, useEventExport } from "../events/EventExport";

const PER_PAGE = 20;

const NO_FILTERS: EventFilterState = {
  search: "",
  sessionId: "",
  userId: "",
  toolName: "",
  toolkitKind: "",
  connection: "",
  source: "",
  success: "",
  from: "",
  to: "",
};

/** The filters that are set, as the events route takes them. */
function filterParams(f: EventFilterState): AuditEventsParams {
  return {
    userId: f.userId,
    toolName: f.toolName,
    toolkitKind: f.toolkitKind,
    connection: f.connection,
    source: f.source,
    sessionId: f.sessionId,
    search: f.search,
    success: f.success === "" ? null : f.success === "true",
    startTime: dayStart(f.from),
    endTime: dayEnd(f.to),
  };
}

/** One page of the events params match, and whether it could not be read at all. */
function useEventPage(params: AuditEventsParams) {
  const { data, isLoading, isError, refetch } = useAuditEvents(params);
  return { data, total: data?.total ?? 0, failed: isError && !data, isLoading, refetch };
}

export function EventsTab({ onNavigate }: { onNavigate?: (path: string) => void }) {
  const [page, setPage] = useState(1);
  const [filterState, setFilterState] = useState<EventFilterState>(() => ({
    ...NO_FILTERS,
    // A tool's page links here with its tool named (#3551).
    toolName: new URLSearchParams(window.location.search).get("tool") ?? "",
  }));
  const [sortBy, setSortBy] = useState<AuditSortColumn>("timestamp");
  const [sortOrder, setSortOrder] = useState<SortOrder>("desc");
  const [selectedEvent, setSelectedEvent] = useState<AuditEvent | null>(null);
  const titleMap = useToolTitleMap();

  const { data: filters } = useAuditFilters();

  // Any filter change resets to the first page: page 4 of the old result set
  // is rarely a page of the new one, and an empty table reads as "no matches".
  const changeFilters = (patch: Partial<EventFilterState>) => {
    setFilterState((prev) => ({ ...prev, ...patch }));
    setPage(1);
    events.clear();
  };

  const handleSort = useCallback(
    (column: AuditSortColumn) => {
      if (sortBy === column) {
        setSortOrder((prev) => (prev === "asc" ? "desc" : "asc"));
      } else {
        setSortBy(column);
        setSortOrder(column === "timestamp" ? "desc" : "asc");
      }
      setPage(1);
    },
    [sortBy],
  );

  const params = useMemo(
    () => ({ ...filterParams(filterState), page, perPage: PER_PAGE, sortBy, sortOrder }),
    [page, filterState, sortBy, sortOrder],
  );

  const { data, total, failed, isLoading, refetch } = useEventPage(params);
  const events = useEventExport(params);

  return (
    <div className="space-y-4">
      <EventFilters
        filters={filters}
        value={filterState}
        onChange={changeFilters}
        onExport={events.save}
        canExport={Boolean(data?.data.length)}
        exporting={events.exporting}
      />
      <ExportNote total={total} atLeast={data?.total_capped} saved={events.saved} error={events.error} />

      {failed ? (
        <LoadFailed title="The events could not be loaded" onRetry={() => void refetch()} />
      ) : (
        <EventsTable
          events={data?.data}
          isLoading={isLoading}
          sortBy={sortBy}
          sortOrder={sortOrder}
          onSort={handleSort}
          onSelect={setSelectedEvent}
          titleMap={titleMap}
        />
      )}

      {total > PER_PAGE && (
        <Pager
          page={page}
          perPage={PER_PAGE}
          total={total}
          atLeast={data?.total_capped}
          onPage={setPage}
        />
      )}

      {selectedEvent && (
        <EventDrawer
          sessionPath={(id) => `/admin/sessions/${encodeURIComponent(id)}`}
          event={selectedEvent}
          steps={data && stepsIn(data.data.map((e) => e.id), selectedEvent.id, (id) => setSelectedEvent(data.data.find((e) => e.id === id) ?? null))}
          onClose={() => setSelectedEvent(null)}
          onNavigate={onNavigate}
        />
      )}
    </div>
  );
}
