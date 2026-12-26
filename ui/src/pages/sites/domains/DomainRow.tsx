import { Globe, Lock } from "lucide-react";
import { useMutation } from "@tanstack/react-query";

import { useSiteDone } from "@/api/sites/base";
import type { OwnDomain } from "@/api/sites/domains";
import { carryOut, type Site } from "@/api/sites/site";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { useAuthStore } from "@/stores/auth";
import { PersonName } from "../frame/SiteHead";
import { Quiet, WebLink } from "../parts";
import { wordsOf, type Navigate } from "../words";
import { DomainMenu, type MenuProps } from "./DomainMenu";
import { DomainHelp } from "./DomainSetup";
import { DomainStatus } from "./DomainStatus";
import { sayOpens } from "./domainWords";

interface Props extends MenuProps {
  onNavigate: Navigate;
}

/** One domain: whether it works, what it opens, and what is left to do. */
export function DomainRow(props: Props) {
  const { site, domain: d, onNavigate } = props;
  const admin = useAuthStore((s) => s.user?.is_admin ?? false);
  const { manage } = site.permissions;
  const Who = d.public ? Globe : Lock;
  return (
    <li aria-label={d.hostname} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-2 border-b px-3.5 py-3 last:border-b-0">
      <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-1.5">
        <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
          <b className="font-semibold wrap-anywhere">{d.state.works ? <WebLink address={`https://${d.hostname}`} /> : d.hostname}</b>
          {d.primary && <Badge>Main domain</Badge>}
          {d.mode === "redirect" && d.redirects_to && <Quiet className="wrap-anywhere">Redirects to {d.redirects_to}</Quiet>}
        </div>
        <DomainStatus state={d.state} />
        <span className="inline-flex items-start gap-1.25"><Who aria-hidden className="mt-0.75 size-3.5 shrink-0 text-muted-foreground" /><span className="min-w-0 wrap-anywhere">{sayOpens(d)}</span></span>
        <Wish site={site} domain={d} />
        <DomainHelp domain={d} site={site.name} manage={manage} admin={admin} onNavigate={onNavigate} after={sayAfter(site, d)} />
        {d.added_at && <Quiet>Added <When at={d.added_at} />{d.added_by && <> by <PersonName email={d.added_by} /></>}</Quiet>}
      </div>
      {manage && <DomainMenu {...props} />}
    </li>
  );
}

function sayAfter(site: Site, d: OwnDomain) {
  if (d.mode === "redirect") return "Visitors are redirected to the main domain.";
  if (d.public) return "Anyone can open this domain without signing in.";
  return `Sign-in is required.${site.permissions.own && !d.request ? " To open it to everyone, choose “Make public” from the menu." : ""}`;
}

/** The wish to make it public, while it waits and once it is approved. */
function Wish({ site, domain: d }: { site: Site; domain: OwnDomain }) {
  const done = useSiteDone(site.name);
  const act = useMutation({ mutationFn: () => carryOut(site.name, d.request!.id), onSuccess: () => done(`${d.hostname} is now public`) });
  if (!d.request || d.public) return null;
  if (d.request.status === "pending") return <Note tone="info" title="Waiting for approval to make this domain public">{d.environment} requires approval for this change. Until then, sign-in is required.</Note>;
  if (d.request.status !== "approved") return null;
  return (
    <Note tone="info" title={<>{d.request.decided_by ? <PersonName email={d.request.decided_by} start /> : "An administrator"} approved making this domain public.</>}>
      {site.permissions.own
        ? <span className="grid justify-items-start gap-1.5">You can now make the domain public.<Button type="button" busy={act.isPending && "Opening…"} onClick={() => act.mutate()}>Make public now</Button>{act.error && <span role="alert" className="text-destructive">The domain could not be made public. {wordsOf(act.error)}</span>}</span>
        : <>Only <PersonName email={site.owner_email} /> or an administrator can now make it public.</>}
    </Note>
  );
}
