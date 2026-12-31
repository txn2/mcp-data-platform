import { useEffect, useState, type ReactNode } from "react";
import { ExternalLink, RefreshCw } from "lucide-react";

import { useDomainWork, type Domain } from "@/api/sites/domains";
import { Button } from "@/components/ui/button";
import { When } from "@/components/ui/values";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { PageLink, Quiet } from "../parts";
import { wordsOf, type Navigate } from "../words";

const secondsTo = (at?: string) => (at ? Math.max(0, Math.ceil((Date.parse(at) - Date.now()) / 1000)) : 0);

/** The seconds until a moment, counted down, or 0. */
function useSecondsTo(at?: string): number {
  const [now, setNow] = useState(() => secondsTo(at));
  useEffect(() => {
    setNow(secondsTo(at));
    if (secondsTo(at) === 0) return;
    const timer = window.setInterval(() => setNow(secondsTo(at)), 1000);
    return () => window.clearInterval(timer);
  }, [at]);
  return now;
}

interface Props {
  domain: Domain;
  /** Left out for an administrator, who may check any domain. */
  site?: string;
  manage: boolean;
}

/** Looks at the domain now, and says when that was done last. */
export function CheckAgain({ domain: d, site, manage }: Props) {
  const at = d.state?.checked_at;
  const last = at && <Quiet>Checked <When at={at} /></Quiet>;
  if (manage) return <Again host={d.hostname} site={site} until={d.state?.check_again_at}>{last}</Again>;
  return last ? <p>{last}</p> : null;
}

function Again({ host, site, until, children }: { host: string; site?: string; until?: string; children: ReactNode }) {
  const { check } = useDomainWork(site);
  const wait = useSecondsTo(until);
  const held = wait > 0 && !check.isPending ? `You can check again in ${plural(wait, "second")}.` : undefined;
  return (
    <div role="status" className="flex flex-wrap items-center gap-x-3 gap-y-1">
      <Button type="button" variant="outline" busy={check.isPending && "Checking…"} reason={held} onClick={() => check.mutate(host)}><RefreshCw aria-hidden />Check again<span className="sr-only"> {host}</span></Button>
      {children}
      {held && <Quiet aria-hidden>{held}</Quiet>}
      {check.error && <span className="text-destructive">The check did not finish. {wordsOf(check.error)}</span>}
    </div>
  );
}

/** Checks a domain from its menu, and says that it was done: the row has the answer. */
export function useLook(site?: string): (host: string) => void {
  const { check } = useDomainWork(site);
  return (host) => check.mutate(host, {
    onSuccess: ({ checked }) => toast({ text: checked === false ? `${host} was just checked. Try again in a minute.` : `${host} checked` }),
    onError: (e) => toast({ text: `The check did not finish. ${wordsOf(e)}` }),
  });
}

/** The run that failed, for administrators. */
function runOf({ routing: r }: Domain): string {
  return r?.run_id && r.run_script_id ? `/admin/automations/${encodeURIComponent(r.run_script_id)}/runs/${encodeURIComponent(r.run_id)}` : "";
}

/** What the script that connects domains said of one that is not ready yet, and since when. */
export function Waiting({ domain: { state, routing } }: Pick<Props, "domain">) {
  if (!state?.waiting_since) return null;
  return (
    <>
      {routing?.message && <p className="wrap-anywhere">{routing.message}</p>}
      <p><Quiet>Waiting since <When at={state.waiting_since} /></Quiet></p>
    </>
  );
}

function WhatFailed({ domain: d, manage, admin }: Props & { admin: boolean }) {
  if (admin) return <p className="wrap-anywhere">The script that connects domains failed{d.state?.detail ? `: ${d.state.detail}` : "."}</p>;
  return <p>{manage ? "Try again. If the problem continues, contact an administrator." : "The people who manage this site can try again."}</p>;
}

/** What to do when the script that connects domains failed, or a domain has waited too long. */
export function ConnectAgain(props: Props & { admin: boolean; onNavigate: Navigate }) {
  const { domain: d, site, manage, admin, onNavigate } = props;
  const { connect } = useDomainWork(site);
  const run = admin ? runOf(d) : "";
  const start = () => connect.mutate(d.hostname, { onSuccess: () => toast({ text: `${d.hostname} is being connected again. This can take a few minutes.` }) });
  return (
    <div className="grid gap-1.5">
      <Waiting domain={d} />
      {!(admin && d.state?.waiting_since) && <WhatFailed {...props} />}
      <div className="flex flex-wrap items-center gap-3 empty:hidden">
        {manage && <Button type="button" variant="outline" busy={connect.isPending && "Starting…"} onClick={start}><RefreshCw aria-hidden />Connect again<span className="sr-only"> {d.hostname}</span></Button>}
        {run && <PageLink to={run} onNavigate={onNavigate}><ExternalLink aria-hidden className="size-3.5" />Open script run</PageLink>}
      </div>
      {connect.error && <p role="alert" className="text-destructive">The script could not be started. {wordsOf(connect.error)}</p>}
    </div>
  );
}
