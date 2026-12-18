import { AlertTriangle, Files, Loader2, RotateCcw } from "lucide-react";
import { useRegisterTable } from "@/api/tables/hooks";
import type { TableRegistration, TableSourceKind } from "@/api/tables/types";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { formatBytes } from "@/lib/format";
import { errorText } from "./registerText";

// ConversionState shows where a file's conversion to Parquet stands (#3147,
// board T2), on the file's own page and on the table's (#3176). The conversion runs on the platform apart from the register that
// started it, so a person can leave the page: while it runs the row says how
// far it has read, and when it fails it says why and offers to register the
// file again. A table being converted to a new version of its file keeps
// answering queries from the version before, and says so.
export function ConversionState({
  kind,
  id,
  reg,
  onRegisterAgain,
  onRegistered,
  canRegister = true,
}: ConversionProps) {
  if (reg.state === "converting") {
    return <Converting reg={reg} />;
  }
  if (reg.state === "failed") {
    return (
      <Failed
        kind={kind}
        id={id}
        reg={reg}
        onRegisterAgain={onRegisterAgain}
        onRegistered={onRegistered}
        canRegister={canRegister}
      />
    );
  }
  return null;
}

interface ConversionProps {
  kind: TableSourceKind;
  id: string;
  reg: TableRegistration;
  /** onRegisterAgain opens the form, for a registration whose options cannot be sent again as they were. */
  onRegisterAgain: () => void;
  /** onRegistered is told of the registration that took the failed one's place. */
  onRegistered?: (reg: TableRegistration) => void;
  /** canRegister is whether this person is offered Register again. */
  canRegister?: boolean;
}

// ConvertedNote says that a table reads a converted copy of its file, and why
// (#3173). The reason carries column names and types in backquotes.
export function ConvertedNote({ reg, file }: { reg: TableRegistration; file: string }) {
  if (!reg.converted || !reg.converted_because || !tableExists(reg)) {
    return null;
  }
  const copy = reg.columns.some((c) => c.stored_as) ? "a converted copy" : "a Parquet copy";
  return (
    <Alert role="note" className="py-2" data-testid="converted-note">
      <Files />
      <AlertTitle className="line-clamp-none break-words">
        Reads {copy} of {file}
      </AlertTitle>
      <AlertDescription>
        <p>
          {reg.converted_because.split("`").map((part, i) =>
            i % 2 === 1 ? (
              <span key={i} className="font-mono break-all">
                {part}
              </span>
            ) : (
              part
            ),
          )}
        </p>
      </AlertDescription>
    </Alert>
  );
}

// ConversionBadge is a conversion in a list row: how far it is, or that it
// failed (#3176).
export function ConversionBadge({ reg }: { reg: TableRegistration }) {
  if (reg.state === "failed") {
    return <Badge variant="danger">Conversion failed</Badge>;
  }
  if (reg.state === "converting") {
    return <Badge variant="info">Converting{(reg.total_bytes ?? 0) > 0 && ` ${percent(reg)}%`}</Badge>;
  }
  return null;
}

// tableExists reports whether the registration's table was made: one waiting
// on its first conversion has no columns yet.
export function tableExists(reg: TableRegistration): boolean {
  return reg.columns.length > 0;
}

// progressText is the board's progress line: "38% (812 MB of 2.1 GB)".
export function progressText(reg: TableRegistration): string {
  const total = reg.total_bytes ?? 0;
  if (total <= 0) {
    return "Reading the file and writing Parquet…";
  }
  const read = reg.read_bytes ?? 0;
  return `Reading the file and writing Parquet… ${percent(reg)}% (${formatBytes(read)} of ${formatBytes(total)})`;
}

function percent(reg: TableRegistration): number {
  const total = reg.total_bytes ?? 0;
  return total > 0 ? Math.min(100, Math.floor(((reg.read_bytes ?? 0) * 100) / total)) : 0;
}

function Converting({ reg }: { reg: TableRegistration }) {
  const done = percent(reg);
  return (
    <div className="mt-2 space-y-1.5" data-testid="table-converting">
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="info">Converting</Badge>
        <span className="text-muted-foreground">{progressText(reg)}</span>
      </div>
      <div
        role="progressbar"
        aria-label="Conversion to Parquet"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={done}
        className="h-1.5 rounded-full bg-muted"
      >
        <div className="h-1.5 rounded-full bg-primary transition-[width]" style={{ width: `${done}%` }} />
      </div>
      <p className="text-muted-foreground">
        {tableExists(reg)
          ? "The table keeps reading the version before until the conversion finishes."
          : "You can leave this page: the table appears when the conversion finishes."}
      </p>
    </div>
  );
}

// registerAgainBody is what Register again sends: the registration as it was
// made, under its own name, which takes the failed record's place. It is null
// when the options cannot be read back from the record: columns given for a
// file whose first conversion failed were never written to it.
export function registerAgainBody(reg: TableRegistration) {
  if (reg.columns_given && reg.columns.length === 0) {
    return null;
  }
  return {
    connection: reg.connection,
    table_name: reg.table,
    follow: reg.follow ? undefined : false,
    repair: reg.repair || undefined,
    header: reg.headerless ? false : undefined,
    columns: reg.columns_given ? reg.columns.map((c) => c.name) : undefined,
  };
}

function Failed({ kind, id, reg, onRegisterAgain, onRegistered, canRegister }: ConversionProps) {
  const register = useRegisterTable(kind, id);
  const again = () => {
    const body = registerAgainBody(reg);
    if (body) {
      register.mutate(body, { onSuccess: onRegistered });
    } else {
      onRegisterAgain();
    }
  };
  return (
    <Alert variant="destructive" className="mt-2 py-2" data-testid="table-conversion-failed">
      <AlertTriangle />
      <AlertDescription>
        <span className="block font-medium">
          {tableExists(reg) ? "The new version was not converted" : "The conversion to Parquet failed"}
        </span>
        {reg.conversion_error}
        {tableExists(reg) && " The table still reads the version before."}
        {canRegister && (
          <span className="mt-1.5 flex items-center gap-2">
            <Button type="button" variant="outline" size="xs" disabled={register.isPending} onClick={again}>
              {register.isPending ? <Loader2 className="animate-spin" /> : <RotateCcw />}
              Register again
            </Button>
            {register.isError && <span className="text-destructive">{errorText(register.error)}</span>}
          </span>
        )}
      </AlertDescription>
    </Alert>
  );
}
