import { useState } from "react";
import { TriangleAlert } from "lucide-react";

import type { Difference } from "@/api/admin/hooks/apiCatalogs";
import type { APICaller, APIChangeOp } from "@/api/admin/hooks/apiChanges";
import { SearchInput } from "@/components/patterns/SearchInput";
import { sayCount } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few } from "@/pages/connections/parts";
import { userPage, USER_WORDS } from "./users";

// What a vendor changed in a description, operation by operation (#3458).

export type Report = Pick<Difference, "from_version" | "to_version" | "added" | "removed" | "changed" | "deprecated" | "truncated">;
type Kind = "removed" | "changed" | "deprecated" | "added";

const KINDS: { kind: Kind; title: string; short: string; text?: string }[] = [
  { kind: "removed", title: "Removed", short: "removed" },
  { kind: "changed", title: "Last changed", short: "changed", text: "The request or the response is different" },
  { kind: "deprecated", title: "Will be removed", short: "outdated", text: "Marked as deprecated by the provider. They still work" },
  { kind: "added", title: "New", short: "new" },
];

const MOST = 500;
const count = (r: Report, kind: Kind) => (r.truncated && r[kind].length >= MOST ? `${sayCount(MOST)} or more` : sayCount(r[kind].length));

/** "1 removed, 2 changed, 3 new", or "" when only the version number is different. */
export const sayCounts = (r: Report): string => KINDS.filter(({ kind }) => r[kind].length > 0).map(({ kind, short }) => `${count(r, kind)} ${short}`).join(", ");

/** "Version 3.1 to 3.2" */
export const sayVersions = ({ from_version, to_version }: Pick<Report, "from_version" | "to_version">): string =>
  (from_version && to_version && from_version !== to_version ? `Version ${from_version} to ${to_version}` : "");

/** The operations that stop working or work differently, and are used here. */
export const usedOf = (r: Report): APIChangeOp[] => [...r.removed, ...r.changed].filter((o) => o.used_by?.length);
export const callersOf = (operations: APIChangeOp[]): APICaller[] => operations.flatMap((o) => o.used_by ?? []);

const PARTS: Record<string, string> = { parameters: "the parameters", request_body: "the request body", responses: "the response" };
const sayParts = (parts: string[]) => {
  const said = parts.map((p, i) => (i === 0 ? (PARTS[p] ?? p) : (PARTS[p] ?? p).charAt(0).toLowerCase() + (PARTS[p] ?? p).slice(1)));
  return said.length > 1 ? `${said.slice(0, -1).join(", ")} and ${said[said.length - 1]}` : said.join("");
};

function Operation({ operation: o, go }: { operation: APIChangeOp & { parts?: string[] }; go: (path: string) => void }) {
  const users = (o.used_by ?? []).filter((u, i, all) => all.findIndex((x) => x.kind === u.kind && x.id === u.id) === i);
  return (
    <li className="border-b py-1.5 last:border-b-0">
      <b className="wrap-anywhere">{o.id}</b>
      <span className="block text-muted-foreground wrap-anywhere"><code className="font-mono text-code">{o.method} {o.path}</code> {o.parts ? sayParts(o.parts) : o.summary?.slice(0, 120)}</span>
      {users.length > 0 && (
        <span className="flex items-start gap-1.5">
          <TriangleAlert aria-hidden className="mt-0.5 size-3.5 shrink-0 text-warn max-md:mt-4" />
          <span className="min-w-0 wrap-anywhere">Used by {users.map((u, i) => <span key={`${u.kind}/${u.id}`}>{i > 0 && " and "}the {USER_WORDS[u.kind]} <InnerLink inText to={userPage(u)} go={go}>“{u.name}”</InnerLink></span>)}</span>
        </span>
      )}
    </li>
  );
}

const SEARCHED = 20;
const FEW = 10;

/** Every operation that is different, what is used here first. */
export function ChangeReport({ report, go }: { report: Report; go: (path: string) => void }) {
  const [text, setText] = useState("");
  const typed = text.trim().toLowerCase();
  const matches = (o: APIChangeOp) => `${o.id} ${o.method} ${o.path} ${(o.used_by ?? []).map((u) => u.name).join(" ")}`.toLowerCase().includes(typed);
  const parts = KINDS.map((k) => ({ ...k, found: report[k.kind].filter(matches).sort((a, b) => (b.used_by?.length ?? 0) - (a.used_by?.length ?? 0)) })).filter((k) => k.found.length > 0);
  const all = KINDS.reduce((n, { kind }) => n + report[kind].length, 0);
  return (
    <div className="grid gap-3">
      {all > SEARCHED && <SearchInput value={text} onChange={(e) => setText(e.target.value)} placeholder="Search operations" aria-label="Search operations in this change" />}
      {parts.length === 0 && <p>{typed ? "No results." : "Only the version number changed. The operations are the same."}</p>}
      {parts.map(({ kind, title, text: what, found }) => (
        <section key={kind} aria-label={title}>
          <h3 className="font-semibold">{title} <span className="font-normal text-muted-foreground">{typed ? sayCount(found.length) : count(report, kind)}</span></h3>
          {what && <p className="text-muted-foreground">{what}.</p>}
          <Few items={found} few={FEW} idOf={(o) => `${o.method} ${o.path} ${o.id}`}>{(o) => <Operation operation={o} go={go} />}</Few>
        </section>
      ))}
      {report.truncated && <p className="text-muted-foreground">Each section lists up to {sayCount(MOST)} operations.</p>}
    </div>
  );
}
