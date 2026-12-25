import type { Health, SiteTraffic as Traffic } from "@/api/admin/hooks/dashboard";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ChartFrame } from "@/components/ui/chart";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useIsMobile } from "@/hooks/useIsMobile";
import { formatCount, formatTook } from "@/lib/chart";
import { plural } from "@/lib/values";
import { mid } from "../address";
import { CopyName } from "./Copies";

const EARLIER = "Earlier copies";
const took = (ms: number | undefined) => (ms === undefined ? "Not measured" : formatTook(ms));

const Name = ({ copy }: { copy: Traffic }) => (
  <span className="inline-flex flex-wrap items-baseline gap-x-2">
    {copy.name ? <CopyName name={copy.name} /> : <><b className="font-semibold">{EARLIER}</b> <span className="font-normal text-muted-foreground">no longer running</span></>}
    {copy.slow && <Badge variant="outline" className="text-warn">Slowest</Badge>}
  </span>
);

function AsTable({ rows }: { rows: Traffic[] }) {
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead scope="col">Copy</TableHead>
          {["Requests", "Server errors", "Half took less than", "19 of 20 less than", "99 of 100 less than"].map((h) => <TableHead key={h} scope="col" className="text-right">{h}</TableHead>)}
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((c) => (
          <TableRow key={c.name}>
            <TableHead scope="row" className="h-auto py-2 text-foreground"><Name copy={c} /></TableHead>
            {[formatCount(c.requests), c.server_errors ? formatCount(c.server_errors) : "None", took(c.half_ms), took(c.p95_ms), took(c.p99_ms)].map((v, i) => <TableCell key={i} className="text-right tabular-nums">{v}</TableCell>)}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

const AsList = ({ rows }: { rows: Traffic[] }) => (
  <ul>
    {rows.map((c) => (
      <li key={c.name} className="grid gap-0.5 border-t py-2.5 first:border-t-0">
        <Name copy={c} />
        <span>{plural(c.requests, "request")}, {c.server_errors ? plural(c.server_errors, "server error") : "no server errors"}</span>
        <span className="text-xs text-muted-foreground">Half took less than {took(c.half_ms)}, 19 of 20 less than {took(c.p95_ms)}, 99 of 100 less than {took(c.p99_ms)}</span>
      </li>
    ))}
  </ul>
);

/** How the requests to published sites are shared by the copies, and which of them is slow. */
export function SiteTraffic({ sites: { recording, copies, earlier }, period, onNavigate }: { sites: Health["sites"]; period: string; onNavigate: (path: string) => void }) {
  const phone = useIsMobile();
  const rows = [...copies, ...(earlier ? [earlier] : [])].filter((c) => c.requests > 0);
  let shown: React.ReactNode = phone ? <AsList rows={rows} /> : <AsTable rows={rows} />;
  if (!recording) shown = <p>Site traffic is not recorded. <Button type="button" variant="link" size="text" onClick={() => onNavigate("/admin/settings/sites")}>Turn it on in Settings, Sites</Button></p>;
  else if (rows.length === 0) shown = <p className="text-muted-foreground">Nobody asked for a page of a site in this time.</p>;
  return (
    <ChartFrame title="Site traffic by copy" sub={`Requests to all sites, ${mid(period)}. Calls of tools and APIs are not in it.${earlier ? " The numbers of a copy begin when it started." : ""}`} height={180}>
      {shown}
      {recording && rows.some((c) => c.slow) && <p className="text-xs text-muted-foreground">“Slowest”: its slow answers took at least twice as long as those of the other copies. See “19 of 20 less than”.</p>}
    </ChartFrame>
  );
}
