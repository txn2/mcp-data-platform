import type { ReactNode } from "react";

import type { ApprovalRequest } from "@/api/portal/hooks/approvals";
import { useNames } from "@/api/portal/hooks/names";
import type { RequestPage, RequestType } from "@/api/portal/hooks/requests";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { openHere } from "@/components/ui/list-name";
import { When } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { formatBytes } from "@/lib/format";
import { inBase } from "@/lib/inApp";
import { entityHref } from "@/lib/entityRefs";
import { plural, sayDateAndHour, shortId } from "@/lib/values";
import { requestPath } from "./words";

type Navigate = (path: string) => void;
type NameOf = (email?: string) => string;
type Row = [label: string, says: ReactNode] | false | undefined | "" | 0;
interface Known {
  page: RequestPage;
  r: ApprovalRequest;
  nameOf: NameOf;
  /** A name that opens its thing. */
  link: (name: ReactNode, to: string | null) => ReactNode;
}

const Small = ({ children }: { children: ReactNode }) => <div className="text-xs text-muted-foreground">{children}</div>;

const stopped = ({ r }: Known): Row => Boolean(r.handlers?.length) && ["Stopped by", r.handlers!.map((h) => <div key={h.id}>{h.script}{h.summary && <Small>“{h.summary}”</Small>}</div>)];
const place = ({ r }: Known): Row => r.target && ["Where", r.target === "prod" ? "On production" : r.target];
/** What is in use today, said as such only while it can still differ from what was asked. */
const inUse = ({ page, nameOf }: Known, label: string, noun: string): Row => {
  const { version, since, by } = page.facts.now;
  return version !== undefined && [label, <>{noun} {version}{since && <Small>since <When at={since} />{by && `, by ${nameOf(by)}`}</Small>}</>];
};
const script = ({ r, link }: Known, label: string): Row => [label, link(r.script_name || "The automation", `/automations/${encodeURIComponent(r.script_id)}`)];
const site = ({ r, link }: Known): Row => [ "Site", link(r.site_name, `/sites/${encodeURIComponent(r.site_name ?? "")}`)];
const application = ({ r, link }: Known): Row => Boolean(r.application_id) && ["Application", link(r.application_name || "The application", `/applications/${encodeURIComponent(r.application_id!)}`)];

const RUN: Record<string, string> = { waiting: "It waits for the answer", running: "It is going on now", succeeded: "It has ended", failed: "It failed", canceled: "It was stopped" };

function run({ page, r, link }: Known): Row {
  const of = page.facts.run;
  if (!of) return false;
  return ["Run", <>{link(`Run of ${sayDateAndHour(new Date(of.at))}`, `/automations/${encodeURIComponent(r.script_id)}/runs/${encodeURIComponent(of.id)}`)}{RUN[of.status] && <Small>{RUN[of.status]}</Small>}</>];
}

function allowed({ r }: Known): Row {
  if (!r.calls_approved) return false;
  return ["Allowed", <>{plural(r.calls_approved, "call")}{r.until && <Small>until {sayDateAndHour(new Date(r.until))}, {r.calls_used ?? 0} used</Small>}</>];
}

function fileFacts({ r, link, nameOf }: Known): Row[] {
  const { file } = r;
  if (!file) return [];
  const before = file.approved_before;
  const others = file.others ?? 0;
  return [
    ["File", link(file.name, entityHref(file.kind, file.id))],
    (file.needed_by.length > 0 || others > 0) && ["Needed by", <>{file.needed_by.map((n) => <div key={n.script_id}>{link(n.script, `/automations/${encodeURIComponent(n.script_id)}`)}{n.waiting > 0 && <Small>{plural(n.waiting, "run")} {n.waiting === 1 ? "is" : "are"} waiting</Small>}</div>)}{others > 0 && <Small>{file.needed_by.length > 0 ? "and " : ""}{others} of other people</Small>}</>],
    ["Saved", <><When at={file.saved_at} />{file.saved_by && <Small>by {nameOf(file.saved_by)}</Small>}</>],
    ["Size", formatBytes(file.size_bytes)],
    ["Approved before", before ? <>Version {before.version}<Small>by {nameOf(before.by)}</Small></> : "No version"],
  ];
}

const OF: Record<RequestType, (k: Known) => Row[]> = {
  call: (k) => [stopped(k), k.r.connection && ["Connection", k.link(k.r.connection, null)], allowed(k)],
  plan: (k) => [script(k, "Automation"), run(k), stopped(k)],
  file: fileFacts,
  handler_version: (k) => [script(k, "Script"), inUse(k, "Checks now", "Version") || ["Checks now", "Nothing"]],
  form: (k) => [script(k, "Form"), inUse(k, "Open now", "Version") || ["Open now", "No version"]],
  site_release: (k) => [site(k), place(k), inUse(k, "There now", "Release")],
  site_public: (k) => [site(k), Boolean(k.page.facts.now.hosts?.length) && ["Address", k.page.facts.now.hosts!.join(", ")], inUse(k, "Shows", "Release")],
  site_redirect: (k) => [site(k), place(k), ["Page paths", k.page.facts.keeps_path ? "Are kept" : "Are not kept"]],
  site_folder: (k) => [site(k), place(k)],
  site_application: (k) => [site(k), application(k)],
  application_identity: (k) => [application(k), place(k)],
  application_release: (k) => [application(k), place(k), inUse(k, "There now", "Version")],
  rename: (k) => [application(k) || script(k, "Automation"), k.page.facts.owner && ["Owner", k.nameOf(k.page.facts.owner)]],
};

/** Who asked, what it is about, who can decide and until when. */
export function About({ page, onNavigate }: { page: RequestPage; onNavigate: Navigate }) {
  const r = page.request;
  const named = (r.approvers ?? []).filter((a) => a !== "administrators");
  const names = useNames([page.requested_by, page.facts.now.by, page.facts.owner, r.file?.saved_by, r.file?.approved_before?.by, ...named]);
  const nameOf: NameOf = (email = "") => names[email.toLowerCase()] ?? email;
  const link: Known["link"] = (name, to) => (to ? <a href={inBase(to)} onClick={openHere(() => onNavigate(to))} className="text-link hover:underline max-md:inline-flex max-md:min-h-11 max-md:min-w-11 max-md:items-center">{name}</a> : name);
  const waits = page.status === "pending";
  const rows: Row[] = [
    ["Asked by", <>{nameOf(page.requested_by)}{r.requester_persona && <Small>as {r.requester_persona}</Small>}</>],
    ["Asked", <When at={page.created_at} />],
    page.by_agent && ["Asked with", "An assistant. Only a person can decide it"],
    ...OF[page.type]({ page, r, nameOf, link }),
    [waits ? "Who can decide" : "Who could decide", ["Any administrator", ...named.map(nameOf)].join(", ")],
    waits && ["Ends", page.expires_at ? <><When at={page.expires_at} /><Small>The request then expires and has to be made again</Small></> : "It waits until someone decides"],
  ];
  return (
    <Card className="grid grid-cols-[minmax(0,1fr)] gap-2.5 px-3.5 py-3">
      <h2 className="font-semibold">About this request</h2>
      <dl className="grid grid-cols-[6.5rem_minmax(0,1fr)] items-baseline gap-x-3 gap-y-2">
        {rows.map((row) => row && <div key={row[0]} className="contents"><dt className="text-muted-foreground">{row[0]}</dt><dd className="min-w-0 wrap-anywhere">{row[1]}</dd></div>)}
      </dl>
      <p className="text-xs text-muted-foreground">Request <span title={page.id}>{shortId(page.id)}</span> <Button type="button" variant="link" className="px-1 text-xs" onClick={() => copyLink(inBase(requestPath(page.id)))}>Copy link</Button></p>
    </Card>
  );
}
