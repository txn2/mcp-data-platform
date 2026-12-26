import { useState } from "react";
import { CircleCheck, CircleX, Hourglass } from "lucide-react";
import { useMutation } from "@tanstack/react-query";

import { useSiteDone } from "@/api/sites/base";
import { carryOut, environmentOf, hideRequest, mayChange, useSiteRequests, type Site, type SiteRequest } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { When } from "@/components/ui/values";
import { plural, sayCount } from "@/lib/values";
import { PersonName } from "../frame/SiteHead";
import { bareAddress, wordsOf, type Navigate } from "../words";

// What waits for an administrator, and what one decided (#3380). Something
// approved is carried out from here, without typing it a second time.

interface Said {
  title: string;
  text?: string;
}
interface Words {
  wait: (r: SiteRequest, site: Site) => Said;
  ok: (r: SiteRequest) => Said & { act: string };
  no: (r: SiteRequest) => string;
  /** What the page says after it was carried out. */
  done: (r: SiteRequest) => string;
}

const at = (r: SiteRequest) => r.environment ?? "";
const folders = (r: SiteRequest) => (r.folders ?? []).join(". ");

const KINDS: Record<SiteRequest["kind"], Words> = {
  promote: {
    wait: (r, s) => ({ title: `Release ${sayCount(r.release ?? 0)} is waiting for approval for ${at(r)}.`, text: environmentOf(s, at(r))?.release ? `Until then, ${at(r)} keeps release ${sayCount(environmentOf(s, at(r))!.release)}.` : undefined }),
    ok: (r) => ({ title: `Release ${sayCount(r.release ?? 0)} was approved for ${at(r)}.`, text: "Promote it to make it visible to visitors.", act: `Promote to ${at(r)}` }),
    no: (r) => `Release ${sayCount(r.release ?? 0)} was declined for ${at(r)}.`,
    done: (r) => `${at(r)} runs release ${sayCount(r.release ?? 0)}`,
  },
  public_domain: {
    wait: (r) => ({ title: `The request to make ${r.domain} public is waiting for approval.`, text: "Until then, only people with access can open it." }),
    ok: (r) => ({ title: `The request to make ${r.domain} public was approved.`, text: "The domain is still private.", act: "Make public" }),
    no: (r) => `The request to make ${r.domain} public was declined.`,
    done: (r) => `${r.domain} is now public`,
  },
  redirect: {
    wait: (r) => ({ title: `The redirect of ${at(r)} is waiting for approval.`, text: "Until then, visitors see the current site." }),
    ok: (r) => ({ title: `The redirect of ${at(r)} to ${bareAddress(r.redirect_to ?? "")} was approved.`, text: "The redirect is not active yet.", act: "Activate redirect" }),
    no: (r) => `The redirect of ${at(r)} was declined.`,
    done: (r) => `${at(r)} now redirects`,
  },
  application_sign_in: {
    wait: (r) => ({ title: `The sign-in change for ${at(r)} is waiting for approval.`, text: "Until then, people sign in with their portal account." }),
    ok: (r) => ({ title: `The sign-in change for ${at(r)} was approved.`, text: "The redirect is not active yet.", act: "Apply change" }),
    no: (r) => `The sign-in change for ${at(r)} was declined.`,
    done: () => "Sign-in changed",
  },
  folder: {
    wait: (r) => ({ title: `The folder change${r.environment ? ` in ${at(r)}` : ""} is waiting for approval.`, text: folders(r) || "Until then, the site uses the current folder." }),
    ok: (r) => ({ title: `The folder change${r.environment ? ` in ${at(r)}` : ""} was approved.`, text: `The site still uses the old folder. ${folders(r)}`, act: "Apply change" }),
    no: (r) => `The folder change${r.environment ? ` in ${at(r)}` : ""} was declined.`,
    done: () => "Folder changed",
  },
};

const FEW = 3;
const LONG_NOTE = 200;

export function Requests({ site, onNavigate }: { site: Site; onNavigate: Navigate }) {
  const { data } = useSiteRequests(site.name, site.permissions.manage);
  const [all, setAll] = useState(false);
  const items = data?.items ?? [];
  if (items.length === 0) return null;
  return (
    <Card role="region" aria-labelledby="site-requests" className="grid grid-cols-[minmax(0,1fr)] gap-1 px-3.5 py-3">
      <h2 id="site-requests" className="font-semibold">{plural(items.length, "request")} for approval</h2>
      <ul>{(all ? items : items.slice(0, FEW)).map((r) => <Row key={r.id} request={r} site={site} onNavigate={onNavigate} />)}</ul>
      {items.length > FEW && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${items.length}`}</Button>}
    </Card>
  );
}

const SIGNS = { pending: Hourglass, approved: CircleCheck, denied: CircleX };
const LOOKS = { pending: "text-muted-foreground", approved: "text-ok", denied: "text-destructive" };

function saidOf(r: SiteRequest, site: Site): Said {
  const words = KINDS[r.kind];
  if (r.status === "pending") return words.wait(r, site);
  return r.status === "approved" ? words.ok(r) : { title: words.no(r) };
}

function Row({ request: r, site, onNavigate }: { request: SiteRequest; site: Site; onNavigate: Navigate }) {
  const Sign = SIGNS[r.status];
  const { title, text } = saidOf(r, site);
  const waits = r.status === "pending";
  return (
    <li className="flex items-start gap-2.5 border-t py-2.5 first:border-t-0 max-md:flex-wrap">
      <Sign aria-hidden className={`mt-0.5 size-4.5 shrink-0 ${LOOKS[r.status]}`} />
      <div className="grid min-w-0 flex-1 gap-0.5 wrap-anywhere max-md:basis-[calc(100%-3rem)]">
        <p><b>{title}</b> {text}</p>
        <p className="text-muted-foreground">{waits ? "Requested" : r.status === "approved" ? "Approved" : "Declined"} by <PersonName email={waits ? r.requested_by : r.decided_by} />, <When at={(!waits && r.decided_at) || r.requested_at} /></p>
        <Words text={(waits ? r.reason : r.comment) ?? ""} />
      </div>
      <Next request={r} site={site} onNavigate={onNavigate} />
    </li>
  );
}

/** What a person wrote about it. */
function Words({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  if (!text) return null;
  const long = text.length >= LONG_NOTE;
  return (
    <div className="grid justify-items-start">
      <q className="border-l-2 pl-2.5 whitespace-pre-line [quotes:none]">{all || !long ? text : `${text.slice(0, 180)}…`}</q>
      {long && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show more"}</Button>}
    </div>
  );
}

function Next({ request: r, site, onNavigate }: { request: SiteRequest; site: Site; onNavigate: Navigate }) {
  const done = useSiteDone(site.name);
  const go = useMutation({ mutationFn: () => carryOut(site.name, r.id) });
  const hide = useMutation({ mutationFn: () => hideRequest(site.name, r.id, true) });
  if (r.status === "pending") return <Button type="button" variant="outline" onClick={() => onNavigate("/approvals")}>Open Approvals</Button>;
  if (r.status === "denied") return <Button type="button" variant="outline" aria-label="Hide request" busy={hide.isPending && "Hiding…"} onClick={() => hide.mutate(undefined, { onSuccess: () => done("Request hidden", () => hideRequest(site.name, r.id, false)) })}>Hide</Button>;
  if (!mayChange(site)) return null;
  return (
    <div className="grid justify-items-end gap-1 max-md:w-full max-md:justify-items-stretch">
      <Button type="button" wrap busy={go.isPending && "Working…"} onClick={() => go.mutate(undefined, { onSuccess: () => done(KINDS[r.kind].done(r)) })}>{KINDS[r.kind].ok(r).act}</Button>
      {go.isError && <p role="alert" className="text-destructive">{wordsOf(go.error)}</p>}
    </div>
  );
}
