import { useState, type ReactNode } from "react";

import type { Contract, Overview } from "@/api/automations/one";
import { Button } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { ItemLink, TagList, When } from "@/components/ui/values";
import { sayCount, sayWhen } from "@/lib/values";
import { linkTo } from "../../routes";
import type { One } from "../useOne";

const FEW = 3;

const Row = ({ label, children }: { label: string; children: ReactNode }) => (
  <div className="grid grid-cols-[6.5rem_minmax(0,1fr)] gap-3 py-1">
    <dt className="text-muted-foreground">{label}</dt>
    <dd className="min-w-0 wrap-anywhere">{children}</dd>
  </div>
);

function Projects({ one: { row, can, go, ask } }: { one: One }) {
  const [all, setAll] = useState(false);
  const { projects } = row;
  if (projects.length === 0) return can ? <Button type="button" variant="link" className="h-auto min-h-0 px-0 max-md:min-h-11" onClick={() => ask("project")}>Add to a project…</Button> : "None";
  return (
    <>
      <ul className="grid gap-2">{(all ? projects : projects.slice(0, FEW)).map((p) => <li key={p.id}><ItemLink name={p.name} href={linkTo(`/projects/${p.id}`)} onOpen={() => go(`/projects/${p.id}`)} /></li>)}</ul>
      {projects.length > FEW && <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `${projects.length - FEW} more`}</Button>}
    </>
  );
}

const keeps = ({ state }: Contract) => Boolean(state?.reads_state || state?.saves_state || state?.revision);

function Owner({ one: { row, nameOf }, overview }: { one: One; overview?: Overview }) {
  if (!row.owner) return <span className="font-medium text-destructive">Nobody</span>;
  const gone = overview?.owner_known === false;
  return <>{nameOf(row.owner)}{gone && <span className="block text-xs text-warn">Nobody with this address has signed in</span>}</>;
}

function Memory({ one: { full, can, open } }: { one: One }) {
  if (!keeps(full.contract)) return "It remembers nothing from one run to the next.";
  return <>It keeps data from one run to the next. {can && <Button type="button" variant="link" aria-label="Show what it remembers" className="h-auto min-h-0 px-0" onClick={() => open("files")}>Show</Button>}</>;
}

/** Whose it is, where it belongs, and what others call it. */
export function DetailsCard({ one, overview }: { one: One; overview?: Overview }) {
  const { row, can, writes, base, go, ask } = one;
  const narrowed = (filter: string, value: string) => `${base}?${new URLSearchParams({ [`f.${filter}`]: value })}`;
  return (
    <DocumentCard title="Details">
      <dl>
        <Row label="Owner"><Owner one={one} overview={overview} /></Row>
        <Row label="Name in code and links"><code className="font-mono text-code">{row.name}</code> {writes && <Button type="button" variant="link" className="h-auto min-h-0 px-0" onClick={() => ask("rename")}>Rename…</Button>}</Row>
        <Row label="Projects"><Projects one={one} /></Row>
        <Row label="Category">{row.category ? <ItemLink name={row.category} href={linkTo(narrowed("category", row.category))} onOpen={() => go(narrowed("category", row.category))} /> : "None"}</Row>
        <Row label="Tags">{row.tags.length ? <TagList tags={row.tags} onOpen={(t) => go(narrowed("tag", t))} /> : "None"}</Row>
        {!row.library && <Row label="Memory between runs"><Memory one={one} /></Row>}
        <Row label="Created"><When at={row.created_at} /></Row>
        {can && overview?.owner_signed_in_at && row.owner && <Row label="Owner last signed in">{sayWhen(new Date(overview.owner_signed_in_at))}</Row>}
      </dl>
    </DocumentCard>
  );
}

/** Of a library: what depends on it. */
export function UsedByCard({ one: { open }, overview }: { one: One; overview?: Overview }) {
  if (!overview) return null;
  const { used_by: n, behind } = overview;
  const older = behind > 0 ? ` ${behind === n ? "All" : sayCount(behind)} of them ${behind === 1 ? "uses" : "use"} an older version.` : "";
  return (
    <DocumentCard title="Used by">
      {n === 0 ? <p className="text-muted-foreground">No automation uses this library yet.</p> : (
        <>
          <p>{sayCount(n)} {n === 1 ? "automation" : "automations"}.{older}</p>
          <div><Button type="button" variant="outline" onClick={() => open("used-by")}>Show them</Button></div>
        </>
      )}
    </DocumentCard>
  );
}
