import { useState } from "react";
import { FilterSelect } from "@/components/patterns/FilterSelect";
import { useInfiniteConfigChangelog } from "@/api/admin/hooks";
import type { ChangelogKind, ConfigChangelogEntry } from "@/api/admin/types";
import { InfiniteFooter } from "@/components/InfiniteFooter";
import { EmptyState } from "@/components/patterns/EmptyState";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { Clock, ChevronDown } from "lucide-react";
import { PanelShell } from "./panels";
import { ErrorBanner } from "./settingsChrome";

// KINDS is what an entry can be about: the filter's label for all of them, and
// what one is called on its row.
const KINDS: { value: ChangelogKind; label: string; one: string }[] = [
  { value: "setting", label: "Settings", one: "Setting" },
  { value: "connection", label: "Connections", one: "Connection" },
  { value: "persona", label: "Personas", one: "Persona" },
  { value: "platform", label: "Instructions and tools", one: "" },
];

const KIND_OPTIONS = [{ value: "", label: "All changes" }, ...KINDS];

const ACTIONS: Record<string, { label: string; variant: "success" | "info" | "danger" }> = {
  create: { label: "Created", variant: "info" },
  delete: { label: "Deleted", variant: "danger" },
};
const UPDATED = { label: "Updated", variant: "success" } as const;

export function ChangelogPage() {
  const [kind, setKind] = useState<ChangelogKind | "">("");
  const { data, isLoading, isError, refetch, hasNextPage, isFetchingNextPage, fetchNextPage } =
    useInfiniteConfigChangelog(kind);
  const entries = data?.data ?? [];

  return (
    <PanelShell
      title="Change Log"
      description="Who changed settings, connections, personas and platform text, and when. Entries for the first three name the changed fields, never their values. Attributes are not recorded here."
      action={
        <FilterSelect
          label="Filter by what changed"
          value={kind}
          onChange={(v) => setKind(v as ChangelogKind | "")}
          options={KIND_OPTIONS}
        />
      }
      notices={
        isError && (
          <ErrorBanner
            message="Failed to load changelog. The server may be unavailable."
            onRetry={() => void refetch()}
          />
        )
      }
    >
      <div className="flex-1 overflow-auto">
        {isLoading ? (
          <p className="py-16 text-center text-sm text-muted-foreground">
            Loading...
          </p>
        ) : entries.length === 0 && !isError ? (
          <div className="p-5">
            <EmptyState icon={Clock}>
              <p>No changes recorded yet</p>
              <p className="mt-1 text-xs">A change appears here once it is saved</p>
            </EmptyState>
          </div>
        ) : (
          <>
            <div className="divide-y">
              {entries.map((e: ConfigChangelogEntry) => (
                <ChangelogRow key={e.id} entry={e} />
              ))}
            </div>
            <div className="p-3">
              <InfiniteFooter
                hasMore={hasNextPage}
                isLoadingMore={isFetchingNextPage}
                onLoadMore={fetchNextPage}
              />
            </div>
          </>
        )}
      </div>
    </PanelShell>
  );
}

// ---------------------------------------------------------------------------
// ChangelogRow
// ---------------------------------------------------------------------------

function ChangelogRow({ entry }: { entry: ConfigChangelogEntry }) {
  const [expanded, setExpanded] = useState(false);
  const hasValue = entry.action === "set" && entry.value != null;

  return (
    <div className="px-5 py-3 transition-colors hover:bg-muted/30">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <WhatChanged entry={entry} />
        <span className="flex-1" />
        <span className="text-xs text-muted-foreground">
          {entry.changed_by || "unknown"}
        </span>
        <span className="text-xs text-muted-foreground">
          {new Date(entry.changed_at).toLocaleString()}
        </span>
        {hasValue && (
          <Button
            type="button"
            variant="ghost"
            size="xs"
            onClick={() => setExpanded((prev) => !prev)}
            className="text-muted-foreground"
          >
            <ChevronDown className={cn("transition-transform", expanded && "rotate-180")} />
            {expanded ? "Hide" : "Show value"}
          </Button>
        )}
      </div>
      {entry.kind !== "platform" && <ChangedFields fields={entry.fields} />}
      {expanded && hasValue && (
        <pre className="mt-2 max-h-60 overflow-auto whitespace-pre-wrap break-words rounded-md border bg-muted/30 p-3 font-mono text-xs">
          {entry.value}
        </pre>
      )}
    </div>
  );
}

function WhatChanged({ entry }: { entry: ConfigChangelogEntry }) {
  const kind = KINDS.find((k) => k.value === entry.kind);
  const action = ACTIONS[entry.action] ?? UPDATED;
  return (
    <>
      {kind?.one && <span className="text-xs text-muted-foreground">{kind.one}</span>}
      <span className="break-all font-mono text-xs text-foreground">{entry.key}</span>
      {/* A write and a delete are both normal outcomes; the tint separates
          them at a glance rather than grading one as a failure. */}
      <Badge variant={action.variant}>{action.label}</Badge>
    </>
  );
}

function ChangedFields({ fields }: { fields: string[] }) {
  if (fields.length === 0) {
    return <p className="mt-1 text-xs text-muted-foreground">No field changed</p>;
  }
  return (
    <p className="mt-1 text-xs text-muted-foreground">
      Fields: <span className="break-words font-mono">{fields.join(", ")}</span>
    </p>
  );
}
