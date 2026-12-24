import { useState } from "react";
import { useProjects } from "@/api/portal/hooks/projects";
import { PROD_ENVIRONMENT, type ContentFailure, type Site, type SiteEnvironment } from "@/api/portal/hooks/sites";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { agoText } from "@/pages/scripts/listingFormat";
import { libraryLabel } from "./siteFolders";
import { orderedEnvironments, when } from "./siteFormat";

// How a site's pages from content stand (#2955): on the Content tab, on each
// environment's card, and as an alert where a record does not render.

/** The records of an environment that do not render. */
function failuresOf(env: SiteEnvironment): ContentFailure[] {
  return env.content?.failures ?? [];
}

/** Where a failure is, as "posts/launch.json line 4". */
function place(f: ContentFailure): string {
  return `${f.record || f.file || ""}${f.line ? ` line ${f.line}` : ""}`.trim();
}

// ContentAlerts says which environments have a record that does not render.
export function ContentAlerts({ site, onNavigate }: { site: Site; onNavigate: (path: string) => void }) {
  return (
    <>
      {orderedEnvironments(site.environments)
        .filter((e) => failuresOf(e).length > 0)
        .map((e) => {
          const bad = failuresOf(e);
          const first = bad[0]!;
          return (
            <Alert key={e.name} variant="destructive" data-testid={`content-failed-${e.name}`}>
              <AlertTitle>{bad.length === 1 ? `1 record in ${e.name} does not render` : `${bad.length.toLocaleString()} records in ${e.name} do not render`}</AlertTitle>
              <AlertDescription>
                <p>
                  {place(first) && <span className="break-all font-mono">{place(first)}: </span>}
                  {first.message}. Visitors still see the last good page.{" "}
                  <button type="button" className="underline" onClick={() => onNavigate(`/sites/${encodeURIComponent(site.name)}/media`)}>
                    Open Content
                  </button>
                </p>
              </AlertDescription>
            </Alert>
          );
        })}
    </>
  );
}

// FolderLines is an environment card's folders (#3162): what each of the site's
// addresses serves there, and when the pages were last rendered.
export function FolderLines({ env }: { env: SiteEnvironment }) {
  const folders = env.folders ?? [];
  const projects = useProjects("any").data?.projects;
  if (folders.length === 0) return null;
  return (
    <div className="space-y-1" data-testid={`env-folders-${env.name}`}>
      <div className="overflow-x-auto rounded-md border">
        <Table aria-label={`Folders of ${env.name}`}>
          <TableHeader>
            <TableRow>
              <TableHead>Address</TableHead>
              <TableHead>Folder</TableHead>
              <TableHead>Serves</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {folders.map((f) => (
              <TableRow key={f.prefix}>
                <TableCell className="font-mono text-[13px]">{f.prefix}</TableCell>
                <TableCell className="whitespace-normal">
                  <div className="[overflow-wrap:anywhere]">{libraryLabel(f, projects)}</div>
                  <div className="text-xs text-muted-foreground">{f.own ? "Its own" : "Site default"}</div>
                </TableCell>
                <TableCell>{f.content ? <Badge variant="info">Pages</Badge> : <Badge variant="muted">Files</Badge>}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      {env.content?.rendered_at && <p className="text-xs text-muted-foreground">Pages rendered {agoText(env.content.rendered_at)}</p>}
    </div>
  );
}

// PagesFromContent is the Content tab's card: an environment's records, the
// pages they make, and the ones that failed.
export function PagesFromContent({ site }: { site: Site }) {
  const envs = orderedEnvironments(site.environments).filter((e) => e.content);
  const [name, setName] = useState(PROD_ENVIRONMENT);
  const env = envs.find((e) => e.name === name) ?? envs[0];
  if (!env?.content) return null;
  const c = env.content;
  const figures: [string, string][] = [
    ["Records", c.records.toLocaleString()],
    ["Pages", c.pages.toLocaleString()],
    ["Last rendered", c.rendered_at ? agoText(c.rendered_at) : "Not yet"],
    ["Records that failed", c.failures.length.toLocaleString()],
  ];
  return (
    <SectionCard
      title="Pages from content"
      action={
        <select className="h-8 rounded-md border bg-background px-2 text-sm" aria-label="Environment" value={env.name} onChange={(e) => setName(e.target.value)}>
          {envs.map((e) => (
            <option key={e.name} value={e.name}>
              {e.name}
            </option>
          ))}
        </select>
      }
    >
      <div className="space-y-3">
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4" data-testid="content-figures">
          {figures.map(([label, value]) => (
            <div key={label} className="rounded-lg border bg-card p-3">
              <p className="text-xs text-muted-foreground">{label}</p>
              <p className="text-lg font-semibold tabular-nums">{value}</p>
            </div>
          ))}
        </div>
        {c.failures.length > 0 && <FailedRecords failures={c.failures} />}
      </div>
    </SectionCard>
  );
}

function FailedRecords({ failures }: { failures: ContentFailure[] }) {
  return (
    <div className="overflow-x-auto" data-testid="content-failures">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Record</TableHead>
            <TableHead>Line</TableHead>
            <TableHead>Error</TableHead>
            <TableHead>Since</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {failures.map((f) => (
            <TableRow key={f.record + f.file + f.line}>
              <TableCell className="whitespace-normal break-all font-mono text-sm">{f.record || f.file}</TableCell>
              <TableCell>{f.line || ""}</TableCell>
              <TableCell className="whitespace-normal">{f.message}</TableCell>
              <TableCell>{f.since ? when(f.since) : ""}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      <p className="mt-2 text-xs text-muted-foreground">A page whose record fails keeps showing its last good version.</p>
    </div>
  );
}
