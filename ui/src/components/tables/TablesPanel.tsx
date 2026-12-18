import { useState } from "react";
import {
  Table2,
  Trash2,
  Loader2,
  AlertTriangle,
  Plus,
  Wrench,
  FileCheck2,
  Pin,
  RefreshCw,
} from "lucide-react";
import {
  useTableRegistrations,
  useTableConnections,
  useUnregisterTable,
} from "@/api/tables/hooks";
import {
  columnTypesText,
  isRegistrableType,
  registrableFormat,
} from "@/api/tables/types";
import type { TableRegistration, TableSourceKind } from "@/api/tables/types";
import { RegisterForm } from "./RegisterForm";
import { ConversionState, tableExists } from "./ConversionState";
import { errorText } from "./registerText";
import { SectionCard } from "@/components/patterns/SectionCard";
import { EmptyState } from "@/components/patterns/EmptyState";
import { CopyButton } from "@/components/provenance/parts";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { byName } from "@/lib/sortByName";

// TablesPanel is the register / unregister surface for a stored file, shared
// by the managed-resource viewer and the asset viewer (#1327). One panel
// serves both because the action is the same on either: point a query engine
// at the file where it already sits, without copying it anywhere.
//
// It renders nothing at all when the deployment cannot register -- no Trino
// connection carries a scratch catalog and schema -- rather than showing a
// control that always refuses.
//
// It is also absent for a reader who cannot act on the file. Registering is
// authority over the file rather than access to it, so the routes behind this
// panel answer a reader as if the file had no tables; rendering the panel for
// them would say "not registered as a table yet" about a file that may well
// be. Such a reader is not left in the dark: a registered file carries its
// table on a search hit and on its fetch document.
export function TablesPanel({
  kind,
  id,
  contentType,
  filename,
  canModify,
}: {
  kind: TableSourceKind;
  id: string;
  /** contentType decides whether the panel appears: only a CSV, JSON lines or Parquet can be a table. */
  contentType: string;
  /** filename seeds the suggested table name. */
  filename?: string;
  /** canModify decides the whole panel: the routes behind it are owner-only. */
  canModify: boolean;
}) {
  const { visible, connections, registrations, isLoading } = usePanelData(
    kind,
    id,
    contentType,
    filename ?? "",
    canModify,
  );
  const [adding, setAdding] = useState(false);
  // What a correction of the file changed, kept after the form closes: the
  // file itself has a new version, which outlives the registration that caused
  // it and is the part the person most needs to see.
  const [repaired, setRepaired] = useState<string | null>(null);
  // Whether the register just made warned that the file's first line reads
  // like a row (#3146): the table is made either way, so the warning is shown
  // beside it rather than as a refusal.
  const [dataFirstLine, setDataFirstLine] = useState(false);

  if (!visible) {
    return null;
  }
  const canOffer = canModify && connections.length > 0;

  return (
    <SectionCard
      title="Query as a table"
      data-testid="tables-panel"
      action={
        <RegisterAction
          shown={canOffer && !adding}
          onClick={() => setAdding(true)}
        />
      }
    >
      <p className="text-xs text-muted-foreground">
        Registering points a query engine at this file where it already sits.
        Nothing is copied, and a table that follows the file moves onto each new
        version as it is written. {columnTypesText(registrableFormat(contentType, filename))}
      </p>

      {adding && (
        <RegisterForm
          kind={kind}
          id={id}
          filename={filename}
          connections={connections}
          onDone={(note, warned) => {
            setRepaired(note ?? null);
            setDataFirstLine(warned ?? false);
            setAdding(false);
          }}
        />
      )}

      {repaired && (
        <Alert className="py-2" data-testid="table-repair-notice">
          <FileCheck2 />
          <AlertDescription>{repaired}</AlertDescription>
        </Alert>
      )}

      {dataFirstLine && (
        <Alert
          variant="warning"
          className="py-2"
          data-testid="table-header-warning"
        >
          <AlertTriangle />
          <AlertDescription>
            <span className="block font-medium">
              The first line looks like data
            </span>
            Its values look like a row, so the table&apos;s columns may be
            named after data and that row is not in the table. If so, register
            again with <span className="font-medium">First line is a header</span>{" "}
            turned off.
          </AlertDescription>
        </Alert>
      )}

      <RegistrationList
        kind={kind}
        id={id}
        registrations={registrations}
        isLoading={isLoading}
        canModify={canModify}
        onRegisterAgain={() => setAdding(true)}
      />
    </SectionCard>
  );
}

// usePanelData reads what the panel needs and decides whether it appears at
// all.
//
// A file that is not a CSV, JSON lines or Parquet cannot be a table, a reader who cannot act on the
// file is answered by the routes as if it had none, and a deployment where no
// connection carries a scratch catalog and schema has nowhere to put one. In
// all three cases the panel is absent rather than empty: an explanation of an
// action that was never available is noise on a page about the file. A file
// that IS registered stays visible either way, because a table someone can
// still query must not vanish from the page just because the connection it
// lives on stopped offering new ones.
function usePanelData(
  kind: TableSourceKind,
  id: string,
  contentType: string,
  filename: string,
  canModify: boolean,
) {
  const eligible = isRegistrableType(contentType, filename) && canModify;
  const connectionQuery = useTableConnections(eligible);
  const registrationQuery = useTableRegistrations(
    kind,
    eligible ? id : undefined,
  );

  const connections = [...(connectionQuery.data?.connections ?? [])].sort(byName((c) => c.name));
  const registrations = registrationQuery.data?.table_registrations ?? [];
  return {
    visible: eligible && (connections.length > 0 || registrations.length > 0),
    connections,
    registrations,
    isLoading: registrationQuery.isLoading,
  };
}

// RegisterAction is the section's own control, rendered only while there is
// somewhere to register onto and no form already open.
function RegisterAction({
  shown,
  onClick,
}: {
  shown: boolean;
  onClick: () => void;
}) {
  if (!shown) {
    return null;
  }
  return (
    <Button type="button" variant="outline" size="xs" onClick={onClick}>
      <Plus />
      Register
    </Button>
  );
}

// RegistrationList renders the tables over a file, or says there are none.
function RegistrationList({
  kind,
  id,
  registrations,
  isLoading,
  canModify,
  onRegisterAgain,
}: {
  kind: TableSourceKind;
  id: string;
  registrations: TableRegistration[];
  isLoading: boolean;
  canModify: boolean;
  onRegisterAgain: () => void;
}) {
  if (isLoading) {
    return <p className="text-xs text-muted-foreground">Loading&hellip;</p>;
  }
  if (registrations.length === 0) {
    return (
      <EmptyState icon={Table2} className="py-6">
        This file is not registered as a table yet.
      </EmptyState>
    );
  }
  return (
    <ul className="space-y-2">
      {registrations.map((reg) => (
        <RegistrationRow
          key={reg.id}
          kind={kind}
          id={id}
          reg={reg}
          canModify={canModify}
          onRegisterAgain={onRegisterAgain}
        />
      ))}
    </ul>
  );
}

// RegistrationRow renders one registered table: where to query it, what its
// columns are called, and the way to take it back out.
function RegistrationRow({
  kind,
  id,
  reg,
  canModify,
  onRegisterAgain,
}: {
  kind: TableSourceKind;
  id: string;
  reg: TableRegistration;
  canModify: boolean;
  onRegisterAgain: () => void;
}) {
  const unregister = useUnregisterTable(kind, id);
  // A compacted window of a webhook source is one partition of the source's
  // table (#1870): the table is not registered over this file, so it neither
  // follows it nor is dropped from here. It goes with the source.
  const webhook = reg.source_kind === "webhook";

  return (
    <li
      data-testid={`table-registration-${reg.id}`}
      className="rounded-md border p-2.5 text-xs"
    >
      <div className="flex items-start justify-between gap-2">
        <RegistrationSummary reg={reg} webhook={webhook} />
        <div className="flex shrink-0 items-center gap-1">
          <CopyButton text={reg.query_table} label="Copy the table name" />
          {canModify && !webhook && (
            <DropTableButton reg={reg} unregister={unregister} />
          )}
        </div>
      </div>

      <ConversionState kind={kind} id={id} reg={reg} onRegisterAgain={onRegisterAgain} />

      <RegistrationNotes reg={reg} />

      <ColumnBadges reg={reg} />

      {unregister.isError && (
        <p className="mt-2 text-destructive">{errorText(unregister.error)}</p>
      )}
    </li>
  );
}

type Unregister = ReturnType<typeof useUnregisterTable>;

// RegistrationSummary is the table's qualified name, where it lives and who
// registered it, and the badges saying how it tracks its file.
function RegistrationSummary({
  reg,
  webhook,
}: {
  reg: TableRegistration;
  webhook: boolean;
}) {
  return (
    <div className="min-w-0 flex-1">
      {/*
        The qualified name is what a reader came for and what they type
        into a query, so it wraps rather than truncating: the asset
        viewer's sidebar is narrow enough that "scratch.uploads..." was all
        of it a CSV asset ever showed. It has no spaces, so the break has
        to be allowed mid-token.
      */}
      <code className="block font-mono text-sm break-all text-foreground">
        {reg.query_table}
      </code>
      <p className="mt-0.5 text-muted-foreground">
        on{" "}
        <span className="font-medium text-foreground">
          {reg.connection}
        </span>{" "}
        · registered by {reg.registered_by}
        {reg.converted && tableExists(reg) && (reg.rows ?? 0) > 0 && (
          <> · {(reg.rows ?? 0).toLocaleString()} rows</>
        )}
      </p>
      <div className="mt-1 flex flex-wrap gap-1">
        {webhook ? (
          <Badge variant="muted">
            Part of webhook source {reg.source_id}
          </Badge>
        ) : (
          <>
            <FollowBadge reg={reg} />
            <RepairBadge reg={reg} />
          </>
        )}
      </div>
    </div>
  );
}

// DropTableButton takes the registered table back out.
function DropTableButton({
  reg,
  unregister,
}: {
  reg: TableRegistration;
  unregister: Unregister;
}) {
  return (
    <Button
      type="button"
      variant="ghost"
      size="xs"
      disabled={unregister.isPending}
      onClick={() => unregister.mutate(reg.id)}
      title="Drop this table"
      aria-label={`Drop ${reg.query_table}`}
    >
      {unregister.isPending ? (
        <Loader2 className="animate-spin" />
      ) : (
        <Trash2 />
      )}
    </Button>
  );
}

// RegistrationNotes says the table reads a Parquet copy, and warns when it is
// behind its file.
function RegistrationNotes({ reg }: { reg: TableRegistration }) {
  return (
    <>
      {reg.converted && tableExists(reg) && (
        <p
          className="mt-1 text-muted-foreground"
          data-testid="table-converted"
        >
          Read from a Parquet copy, rebuilt with each new version of the file.
        </p>
      )}

      {reg.stale && (
        <Alert variant="warning" className="mt-2 py-2">
          <AlertTriangle />
          <AlertDescription>{behindText(reg)}</AlertDescription>
        </Alert>
      )}
    </>
  );
}

// ColumnBadges names the table's columns.
function ColumnBadges({ reg }: { reg: TableRegistration }) {
  if (reg.columns.length === 0) return null;
  return (
    <div className="mt-2 flex flex-wrap gap-1">
      {reg.columns.map((c) => (
        <Badge
          key={c.name}
          variant="muted"
          className="rounded px-1.5 font-mono"
        >
          {c.name}
          {/* A typed table's column carries its type; a CSV's are all
              VARCHAR, which the panel's sentence already says (#1833). */}
          {reg.format === "csv" || !reg.format ? null : (
            <span className="ml-1 opacity-70">{c.type}</span>
          )}
        </Badge>
      ))}
    </div>
  );
}

// FollowBadge says which rule a table was registered under. A following table
// is the ordinary case and is labelled so a reader knows the next version of
// the file will reach it; a pinned one is the choice, and says so.
function FollowBadge({ reg }: { reg: TableRegistration }) {
  if (reg.follow) {
    return (
      <Badge variant="muted" className="gap-1">
        <RefreshCw aria-hidden className="size-3" />
        Follows the file
      </Badge>
    );
  }
  return (
    <Badge variant="muted" className="gap-1">
      <Pin aria-hidden className="size-3" />
      Pinned to its version
    </Badge>
  );
}

// RepairBadge says that this table corrects its file: a new version that a
// query engine cannot read past, in one of the ways the platform can correct,
// is saved corrected as the file's next version and the table moves onto that
// version (#1577). A reader of the file's version history will find versions
// nobody typed, so the table that produces them says so.
//
// It is shown only for a table that follows its file, because that is the only
// table it does anything for: a pinned table is not moved onto a new version
// at all, so it never meets one to correct.
function RepairBadge({ reg }: { reg: TableRegistration }) {
  if (!reg.follow || !reg.repair) {
    return null;
  }
  return (
    <Badge
      variant="muted"
      className="gap-1"
      title="A new version of this file that cannot be read as a table is saved corrected, and the table moves onto the corrected version."
    >
      <Wrench aria-hidden className="size-3" />
      Corrects the file
    </Badge>
  );
}

// behindText is what a table that is behind its file is told. A pinned table
// is behind by design and moves on a re-registration; a following one is
// behind because its last follow failed, and the reason is the whole message.
function behindText(reg: TableRegistration): string {
  if (reg.follow && reg.follow_error) {
    return (
      "This table follows the file but could not be moved onto its current version: " +
      reg.follow_error +
      " It stays on the older version until it is registered again."
    );
  }
  return (
    "This file has a newer version than the table points at, so the table still returns the " +
    "older one. Register it again to move the table to the current version."
  );
}
