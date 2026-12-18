import { useState } from "react";
import { Loader2 } from "lucide-react";
import { useRegisterTable } from "@/api/tables/hooks";
import type { TableSourceKind } from "@/api/tables/types";
import { RefusalDialog } from "./RefusalDialog";
import { errorText, needsRepair, suggestName } from "./registerText";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

// RegisterForm is the register action: which connection, and what to call the
// table. The connection list is the only source of choices, so every option it
// offers is one the platform will accept.
export function RegisterForm({
  kind,
  id,
  filename,
  connections,
  onDone,
}: {
  kind: TableSourceKind;
  id: string;
  filename?: string;
  connections: {
    name: string;
    description?: string;
    catalog: string;
    schema: string;
  }[];
  /**
   * onDone closes the form, carrying what a correction of the file changed
   * and whether the register warned that the first line reads like a row.
   */
  onDone: (repaired?: string, warned?: boolean) => void;
}) {
  const [connection, setConnection] = useState(connections[0]?.name ?? "");
  const [tableName, setTableName] = useState("");
  // Following is the default: a person replacing the file expects the table
  // over it to read the new contents. Pinning is the choice, made here.
  const [follow, setFollow] = useState(true);
  // A CSV's first line names its columns unless the person says it does not
  // (#3146); off, the names typed here name the columns, or col1, col2...
  const [headerRow, setHeaderRow] = useState(true);
  const [columnNames, setColumnNames] = useState("");
  const register = useRegisterTable(kind, id);

  const target = connections.find((c) => c.name === connection);

  const send = (repair: boolean) => {
    register.mutate(
      {
        connection,
        table_name: tableName.trim() || undefined,
        repair: repair || undefined,
        follow: follow ? undefined : false,
        header: headerRow ? undefined : false,
        columns: headerRow ? undefined : columnList(columnNames),
      },
      {
        onSuccess: (reg) =>
          onDone(reg.repaired, (reg.warnings?.length ?? 0) > 0),
      },
    );
  };

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    send(false);
  };

  return (
    <form
      onSubmit={submit}
      className="space-y-3 rounded-md border bg-muted/30 p-3"
    >
      <div className="space-y-1.5">
        <Label htmlFor="table-connection" className="text-xs">
          Connection
        </Label>
        <Select value={connection} onValueChange={setConnection}>
          <SelectTrigger id="table-connection" size="sm" className="w-full">
            <SelectValue placeholder="Choose a connection" />
          </SelectTrigger>
          <SelectContent>
            {connections.map((c) => (
              <SelectItem key={c.name} value={c.name}>
                {c.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {target && (
          <p className="text-xs text-muted-foreground">
            The table is created in{" "}
            <code className="font-mono">
              {target.catalog}.{target.schema}
            </code>
            , a workspace everyone with this connection can read.
          </p>
        )}
      </div>

      <div className="space-y-1.5">
        <Label htmlFor="table-name" className="text-xs">
          Table name{" "}
          <span className="font-normal text-muted-foreground">(optional)</span>
        </Label>
        <Input
          id="table-name"
          value={tableName}
          onChange={(e) => setTableName(e.target.value)}
          placeholder={filename ? suggestName(filename) : "vendor_keys"}
          className="h-8 text-sm"
        />
        {/*
          The prefix separates personas, not people: two analysts share it. So
          the hint has to say what actually happens on a name that is taken,
          which the registrar decides by who registered it rather than by the
          prefix (mayReplace, internal/platform/tableregister/registrar.go).
        */}
        <p className="text-xs text-muted-foreground">
          Your persona is added as a prefix. The schema is shared, so reusing a
          name you registered replaces that table, and a name someone else
          registered is refused.
        </p>
      </div>

      <div className="space-y-1.5">
        <label className="flex items-start gap-2 text-xs">
          <input
            type="checkbox"
            className="mt-0.5"
            checked={headerRow}
            onChange={(e) => setHeaderRow(e.target.checked)}
            data-testid="table-header"
          />
          <span>
            <span className="font-medium">First line is a header</span>
            <span className="block text-muted-foreground">
              Its values name the columns and it is not a row. Turn off for a
              file whose first line is already data.
            </span>
          </span>
        </label>
      </div>

      {!headerRow && (
        <div className="space-y-1.5">
          <Label htmlFor="table-columns" className="text-xs">
            Column names{" "}
            <span className="font-normal text-muted-foreground">(optional)</span>
          </Label>
          <Input
            id="table-columns"
            value={columnNames}
            onChange={(e) => setColumnNames(e.target.value)}
            placeholder="zip varchar, city, state"
            className="h-8 font-mono text-sm"
          />
          <p className="text-xs text-muted-foreground">
            Comma-separated, with an optional type:{" "}
            <code className="font-mono">zip varchar, city, state</code>. Left
            empty: col1, col2, col3.
          </p>
        </div>
      )}

      <div className="space-y-1.5">
        <label className="flex items-start gap-2 text-xs">
          <input
            type="checkbox"
            className="mt-0.5"
            checked={follow}
            onChange={(e) => setFollow(e.target.checked)}
            data-testid="table-follow"
          />
          <span>
            <span className="font-medium">Follow the file</span>
            <span className="block text-muted-foreground">
              Each new version of the file moves the table onto it, so a refresh
              by a person or a script is what the table reads next. Turn this
              off to pin the table to the version it is registered over.
            </span>
          </span>
        </label>
      </div>

      {register.isError && (
        <RefusalDialog
          reason={errorText(register.error)}
          repairable={needsRepair(register.error)}
          pending={register.isPending}
          follow={follow}
          onRepair={() => send(true)}
          onClose={() => register.reset()}
        />
      )}

      <div className="flex justify-end gap-2">
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={() => onDone()}
        >
          Cancel
        </Button>
        <Button
          type="submit"
          size="sm"
          disabled={!connection || register.isPending}
        >
          {register.isPending && <Loader2 className="animate-spin" />}
          {register.isPending ? "Registering…" : "Register"}
        </Button>
      </div>
    </form>
  );
}

// columnList splits the column names a person typed, comma-separated, each
// "name" or "name TYPE". A type may carry its own comma -- DECIMAL(10,2) -- so
// a comma inside parentheses does not split. Nothing typed is no names.
function columnList(text: string): string[] | undefined {
  const out: string[] = [];
  let depth = 0;
  let cur = "";
  for (const ch of text) {
    if (ch === "(") depth++;
    if (ch === ")") depth = Math.max(0, depth - 1);
    if (ch === "," && depth === 0) {
      out.push(cur.trim());
      cur = "";
      continue;
    }
    cur += ch;
  }
  out.push(cur.trim());
  const names = out.filter((n) => n !== "");
  return names.length > 0 ? names : undefined;
}
