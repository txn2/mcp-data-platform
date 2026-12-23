import { Download } from "lucide-react";
import { FilterSelect } from "@/components/patterns/FilterSelect";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import type { AuditFiltersResponse } from "@/api/admin/types";
import { principalOptions } from "@/lib/formatUser";
import { sortNames } from "@/lib/sortByName";

// EventFilters is the events table's facet bar: free-text search, the seven
// dimensions the audit index is queryable on, and the export of whatever the
// filters currently select. Extracted from EventsTab.tsx (#1207).

export interface EventFilterState {
  search: string;
  // sessionId narrows the table to one session's calls. It is free text
  // rather than a facet because the distinct session ids are unbounded; the
  // value arrives from the sessions list or the drawer's session link.
  sessionId: string;
  userId: string;
  toolName: string;
  toolkitKind: string;
  connection: string;
  source: string;
  success: string;
  // from and to are the first and the last day shown, as a date input holds
  // them (2026-12-14); "" is any date.
  from: string;
  to: string;
}

/** The start of a day where the reader is, as the server takes a time. */
export const dayStart = (day: string) => instant(`${day}T00:00:00`);

/** The last moment of a day where the reader is. */
export const dayEnd = (day: string) => instant(`${day}T23:59:59.999`);

/** A local time as the server takes one, undefined when it names none. */
function instant(local: string): string | undefined {
  const at = new Date(local);
  return Number.isNaN(at.getTime()) ? undefined : at.toISOString();
}

/** A facet's options: the unfiltered choice, then its values by name, the
 * chosen one among them even when no event has it yet. */
function facetOptions(all: string, values: string[] = [], chosen = "") {
  const names = chosen && !values.includes(chosen) ? [...values, chosen] : values;
  return [{ value: "", label: all }, ...sortNames(names).map((v) => ({ value: v, label: v }))];
}

export function EventFilters({
  filters,
  value,
  onChange,
  onExport,
  canExport,
  exporting,
}: {
  // The distinct values the audit index holds for each dimension.
  filters?: AuditFiltersResponse;
  value: EventFilterState;
  onChange: (patch: Partial<EventFilterState>) => void;
  onExport: (format: "csv" | "json") => void;
  canExport: boolean;
  /** The format being saved now. */
  exporting?: "csv" | "json" | null;
}) {
  return (
    <div className="flex flex-wrap items-center gap-3">
      <Input
        type="text"
        value={value.search}
        onChange={(e) => onChange({ search: e.target.value })}
        placeholder="Search events..."
        aria-label="Search events"
        className="h-8 w-56"
      />
      <FilterSelect
        label="Filter by user"
        className="max-w-56"
        value={value.userId}
        onChange={(userId) => onChange({ userId })}
        options={[
          { value: "", label: "All Users" },
          ...principalOptions(filters?.users, filters?.user_labels),
        ]}
      />
      <FilterSelect
        label="Filter by tool"
        value={value.toolName}
        onChange={(toolName) => onChange({ toolName })}
        options={facetOptions("All Tools", filters?.tools, value.toolName)}
      />
      <FilterSelect
        label="Filter by toolkit"
        title="Filter by toolkit kind (api, trino, s3, search, knowledge, memory)"
        value={value.toolkitKind}
        onChange={(toolkitKind) => onChange({ toolkitKind })}
        options={facetOptions("All Toolkits", filters?.toolkit_kinds)}
      />
      <FilterSelect
        label="Filter by connection"
        className="max-w-56"
        value={value.connection}
        onChange={(connection) => onChange({ connection })}
        options={facetOptions("All Connections", filters?.connections)}
      />
      <FilterSelect
        label="Filter by source"
        title="mcp: agents over MCP. rest: NiFi/cronjobs via gateway REST shim. admin: portal-driven tool runs."
        value={value.source}
        onChange={(source) => onChange({ source })}
        options={facetOptions("All Sources", filters?.sources)}
      />
      <Input
        type="text"
        value={value.sessionId}
        onChange={(e) => onChange({ sessionId: e.target.value })}
        placeholder="Session ID"
        aria-label="Filter by session ID"
        title="Show only the calls one session made. Open the session itself from the Sessions page."
        className="h-8 w-48 font-mono text-xs"
      />
      <FilterSelect
        label="Filter by status"
        value={value.success}
        onChange={(success) => onChange({ success })}
        options={[
          { value: "", label: "All Status" },
          { value: "true", label: "Success" },
          { value: "false", label: "Failed" },
        ]}
      />

      <DayInput label="From" value={value.from} max={value.to} onChange={(from) => onChange({ from })} />
      <DayInput label="To" value={value.to} min={value.from} onChange={(to) => onChange({ to })} />

      <div className="ml-auto flex gap-2">
        {(["csv", "json"] as const).map((format) => (
          <Button
            key={format}
            type="button"
            variant="outline"
            size="sm"
            onClick={() => onExport(format)}
            disabled={!canExport || !!exporting}
            className="text-muted-foreground"
          >
            <Download />
            {exporting === format ? "Exporting…" : `Export ${format.toUpperCase()}`}
          </Button>
        ))}
      </div>
    </div>
  );
}

/** DayInput is one end of the period shown: any date until one is chosen. */
function DayInput({ label, value, min, max, onChange }: {
  label: string;
  value: string;
  min?: string;
  max?: string;
  onChange: (day: string) => void;
}) {
  return (
    <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
      {label}
      <Input
        type="date"
        value={value}
        min={min || undefined}
        max={max || undefined}
        onChange={(e) => onChange(e.target.value)}
        title={value ? undefined : "Any date"}
        className="h-8 w-36 text-foreground"
      />
    </label>
  );
}
