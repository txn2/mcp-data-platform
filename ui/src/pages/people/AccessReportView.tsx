import { usePersonAccess } from "@/api/admin/hooks";
import type { AccessReport, AccessRow } from "@/api/admin/types";
import { LoadingIndicator } from "@/components/LoadingIndicator";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Card } from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";

// AccessReportView is a person's access (#2882): every tool and connection,
// the persona granting each and the rule that does it, why each other persona
// does not, and a call split across two personas that no one persona allows.

export function AccessReportView({ email, name }: { email: string; name: string }) {
  const { data, isLoading, error } = usePersonAccess(email, true);
  if (isLoading) {
    return (
      <div className="flex justify-center py-8">
        <LoadingIndicator />
      </div>
    );
  }
  if (error || !data) {
    return (
      <Alert variant="destructive" className="py-2">
        <AlertDescription>{name}'s access could not be read.</AlertDescription>
      </Alert>
    );
  }
  return <Report report={data} name={name} />;
}

function Report({ report, name }: { report: AccessReport; name: string }) {
  const label = (n: string) => report.personas.find((p) => p.name === n)?.display_name || n;
  const held = report.personas.map((p) => p.display_name || p.name);
  return (
    <section aria-label={`${name}'s access`} className="flex flex-col gap-4">
      <div>
        <h2 className="text-lg font-semibold">{name}'s access</h2>
        <p className="text-sm text-muted-foreground">
          {held.length === 0
            ? `${name} holds no persona.`
            : `${held.join(" and ")}${report.combined && held.length > 1 ? ", combined" : ""}. Each row says which persona grants it.`}
        </p>
      </div>
      {report.split && (
        <Alert>
          <AlertDescription>
            A call is allowed only when one persona allows the tool, the connection and the route together.{" "}
            {name} can't call <code>{report.split.tool}</code> on <code>{report.split.connection}</code>:{" "}
            {label(report.split.tool_from)} has the tool and {label(report.split.connection_from)} has the connection.
          </AlertDescription>
        </Alert>
      )}
      <div className="grid gap-4 lg:grid-cols-2">
        <Rows title="Tools" head="Tool" rows={report.tools} label={label} none="Not granted" />
        <Rows title="Connections" head="Connection" rows={report.connections} label={label} none="Not reachable" />
      </div>
      <Card className="gap-2 p-5">
        <h3 className="text-base font-semibold">Portal</h3>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Area</TableHead>
              <TableHead>Level</TableHead>
              <TableHead>Granted by</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {report.portal.map((r) => (
              <TableRow key={r.area}>
                <TableCell>{r.area}</TableCell>
                <TableCell>{r.level}</TableCell>
                <TableCell>{r.granted_by.map(label).join(", ") || "—"}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </Card>
    </section>
  );
}

function Rows({
  title,
  head,
  rows,
  label,
  none,
}: {
  title: string;
  head: string;
  rows: AccessRow[];
  label: (n: string) => string;
  none: string;
}) {
  return (
    <Card className="gap-2 p-5">
      <h3 className="text-base font-semibold">{title}</h3>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{head}</TableHead>
            <TableHead>Granted by</TableHead>
            <TableHead>Rule</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((r) => (
            <TableRow key={r.name}>
              <TableCell className="font-mono text-xs">{r.name}</TableCell>
              <TableCell className={r.granted_by.length ? undefined : "text-muted-foreground"}>
                {r.granted_by.length ? r.granted_by.map(label).join(", ") : none}
              </TableCell>
              <TableCell className="text-xs text-muted-foreground">
                {r.granted_by.length ? r.rule && <code>{r.rule}</code> : whyNot(r, label)}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Card>
  );
}

/** whyNot says why each persona does not grant a row. */
export function whyNot(r: AccessRow, label: (n: string) => string): string {
  if (r.not_granted.length === 0) return "No persona allows it";
  return r.not_granted
    .map((n) => `${label(n.persona)} ${n.why === "denies" ? "denies it" : "doesn't allow it"}`)
    .join(", ");
}
