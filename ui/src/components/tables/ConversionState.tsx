import { AlertTriangle, Loader2, RotateCcw } from "lucide-react";
import { useRegisterTable } from "@/api/tables/hooks";
import type { TableRegistration, TableSourceKind } from "@/api/tables/types";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { formatBytes } from "@/lib/format";
import { errorText } from "./registerText";

// ConversionState shows where a CSV's conversion to Parquet stands (#3147,
// board T2). The conversion runs on the platform apart from the register that
// started it, so a person can leave the page: while it runs the row says how
// far it has read, and when it fails it says why and offers to register the
// file again. A table being converted to a new version of its file keeps
// answering queries from the version before, and says so.
export function ConversionState({
  kind,
  id,
  reg,
  onRegisterAgain,
}: {
  kind: TableSourceKind;
  id: string;
  reg: TableRegistration;
  /** onRegisterAgain opens the form, for a registration whose options cannot be sent again as they were. */
  onRegisterAgain: () => void;
}) {
  if (reg.state === "converting") {
    return <Converting reg={reg} />;
  }
  if (reg.state === "failed") {
    return <Failed kind={kind} id={id} reg={reg} onRegisterAgain={onRegisterAgain} />;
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
    return "Reading the CSV and writing Parquet…";
  }
  const read = reg.read_bytes ?? 0;
  return `Reading the CSV and writing Parquet… ${percent(reg)}% (${formatBytes(read)} of ${formatBytes(total)})`;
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

function Failed({
  kind,
  id,
  reg,
  onRegisterAgain,
}: {
  kind: TableSourceKind;
  id: string;
  reg: TableRegistration;
  onRegisterAgain: () => void;
}) {
  const register = useRegisterTable(kind, id);
  const again = () => {
    const body = registerAgainBody(reg);
    if (body) {
      register.mutate(body);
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
        <span className="mt-1.5 flex items-center gap-2">
          <Button type="button" variant="outline" size="xs" disabled={register.isPending} onClick={again}>
            {register.isPending ? <Loader2 className="animate-spin" /> : <RotateCcw />}
            Register again
          </Button>
          {register.isError && <span className="text-destructive">{errorText(register.error)}</span>}
        </span>
      </AlertDescription>
    </Alert>
  );
}
