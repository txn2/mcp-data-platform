import type { ReactNode } from "react";
import { Check } from "lucide-react";

import type { Domain, DomainState } from "@/api/sites/domains";
import { Note } from "@/components/ui/say";
import { listed } from "@/lib/peopleWords";
import { cn } from "@/lib/utils";
import { Quiet } from "../parts";
import type { Navigate } from "../words";
import { CheckAgain, ConnectAgain } from "./CheckAgain";
import { DnsRecords, OwnInstructions } from "./DnsRecords";
import { inSetup, wantsRecord } from "./domainWords";

export interface DomainHelpProps {
  domain: Domain & { state: DomainState };
  /** Left out in the list of all domains. */
  site?: string;
  manage: boolean;
  admin: boolean;
  /** Whether the portal can tell its own addresses from others. Left out where nobody said. */
  addressesKnown?: boolean;
  onNavigate: Navigate;
  /** What the last step says about who can open it. */
  after: ReactNode;
}

type At = "done" | "now" | "later";

const CIRCLE: Record<At, string> = { done: "border-ok text-ok", now: "border-primary bg-primary text-primary-foreground", later: "border-input text-muted-foreground" };

function Step({ n, at, title, children }: { n: number; at: At; title: string; children?: ReactNode }) {
  return (
    <li aria-current={at === "now" ? "step" : undefined} className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-2.5">
      <span aria-hidden className={cn("inline-flex size-6 items-center justify-center rounded-full border text-xs font-semibold", CIRCLE[at])}>{at === "done" ? <Check className="size-3.5" /> : n}</span>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2 pt-0.5">
        <span className={cn("font-semibold", at === "later" && "text-muted-foreground")}>{title}{at === "done" && <span className="sr-only">, done</span>}</span>
        {children}
      </div>
    </li>
  );
}

/** What the last look at the name found, and what to change. */
function RecordFound({ state: s }: { state: DomainState }) {
  const where = s.addresses?.length ? listed(s.addresses) : "";
  if (s.kind === "other_server") return <Note tone="warn" title="The domain points to another server.">{where && `It points to ${where}. `}Change the record to the values below, and remove other records with the same name.</Note>;
  if (s.kind === "private_address") return <Note tone="warn" title="The domain points to a private address.">{where && `It points to ${where}. `}Browsers outside your network cannot open it. Change the record to the values below. If people open the website only inside your network, this can be right, but the portal cannot check its certificate.</Note>;
  return <p>Create this record where your organization manages its domains, for example at the company that sold it.{s.kind === "no_record" && " No record was found yet. A new record can take a few hours to work."}</p>;
}

/** A record that names an address is only written where the portal knows its own. */
function sayFound(d: Domain, known?: boolean): string {
  if (known === false) return "A DNS record exists. The portal cannot tell whether it is the right one, because its own addresses are not in the settings.";
  return known || d.records?.some((r) => r.type !== "CNAME") ? "The record is correct." : "A DNS record exists.";
}

function Certificate({ domain: d, admin, addressesKnown }: Pick<DomainHelpProps, "domain" | "admin" | "addressesKnown">) {
  const { state, routing } = d;
  return (
    <>
      <p>
        {sayFound(d, addressesKnown)} {routing ? "The portal now connects the domain and its certificate by itself. This can take a few minutes." : admin ? "Now connect the domain and its certificate in your network. If something does this automatically, wait a few minutes." : "An administrator of this portal now has to connect the domain and its certificate. Ask one, or wait a few minutes if your portal does this automatically."}
      </p>
      {admin && state.detail && <p className="wrap-anywhere"><b className="font-semibold">What the last check found:</b> {state.detail}</p>}
    </>
  );
}

/** The steps from a new domain to one that opens the website, the present one with what to do. */
function Steps({ domain: d, site, manage, admin, addressesKnown, onNavigate, after }: DomainHelpProps) {
  const record = wantsRecord(d.state);
  const again = <CheckAgain domain={d} site={site} manage={manage} />;
  return (
    <ol aria-label={`Setting up ${d.hostname}`} className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <Step n={1} at={record ? "now" : "done"} title="Create the DNS record">
        {record && (
          <>
            <RecordFound state={d.state} />
            {(manage || admin) && <DnsRecords domain={d} admin={admin} onNavigate={onNavigate} />}
            {manage && site && <OwnInstructions site={site} host={d.hostname} />}
            {again}
          </>
        )}
      </Step>
      <Step n={2} at={record ? "later" : "now"} title="Wait for the certificate">
        {!record && <><Certificate domain={d} admin={admin} addressesKnown={addressesKnown} />{again}</>}
      </Step>
      <Step n={3} at="later" title={d.environment ? "Open the website at this domain" : "Open the application at this domain"}><Quiet>{after}</Quiet></Step>
    </ol>
  );
}

/** What is left to do for a domain, or nothing where it simply works. */
export function DomainHelp(props: DomainHelpProps) {
  const { domain: d, admin, site, manage } = props;
  const { kind } = d.state;
  if (inSetup(d.state)) return <Steps {...props} />;
  if (kind === "routing_failed") return <ConnectAgain {...props} />;
  if (kind === "ok") return null;
  return (
    <div className="grid gap-1.5">
      <p>The certificate should have been renewed by now. {admin ? "Check the certificate service of this portal." : "Tell an administrator of this portal."}</p>
      {admin && d.state.detail && <p className="wrap-anywhere"><b className="font-semibold">What the last check found:</b> {d.state.detail}</p>}
      <CheckAgain domain={d} site={site} manage={manage} />
    </div>
  );
}
