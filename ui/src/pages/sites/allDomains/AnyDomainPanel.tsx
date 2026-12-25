import { ExternalLink } from "lucide-react";

import type { AnyDomain } from "@/api/sites/domains";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { Fact, Facts, When } from "@/components/ui/values";
import { CheckAgain } from "../domains/CheckAgain";
import { DomainHelp } from "../domains/DomainSetup";
import { DomainStatus } from "../domains/DomainStatus";
import type { Navigate } from "../words";
import { whereOf } from "./words";

const FEW = 5;

function sayOpen(d: AnyDomain): string {
  if (d.access === "endpoints") return "Each endpoint of the application decides";
  if (d.redirects_to) return `As at ${d.redirects_to}`;
  return d.access === "anyone" ? "Anyone, without signing in" : "People must sign in";
}
function sayHere(d: AnyDomain): string {
  if (d.primary) return "Main domain";
  return d.mode === "redirect" ? `Visitors are redirected to ${d.redirects_to ?? "the main domain"}` : "The website opens";
}
const sayAfter = (d: AnyDomain) => {
  if (d.opens === "application") return "Each endpoint of the application decides who can open it.";
  return d.access === "anyone" ? "Anyone can open it without signing in." : "People must sign in. It is made public on the page of the site.";
};

/** One domain beside the list, in the words of the page of its site. */
export function AnyDomainPanel({ domain: d, addressesKnown, onRemove, onNavigate }: { domain: AnyDomain; addressesKnown?: boolean; onRemove: () => void; onNavigate: Navigate }) {
  const home = whereOf(d);
  const { state } = d;
  if (!state) return null;
  return (
    <>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
        <DomainStatus state={state} />
        <DomainHelp domain={{ ...d, state }} manage admin addressesKnown={addressesKnown} onNavigate={onNavigate} after={sayAfter(d)} />
        {addressesKnown === false && state.kind === "no_record" && <p className="text-muted-foreground">If a record exists, the portal cannot compare it, because its own addresses are not in the settings for sites.</p>}
        {state.kind === "ok" && <CheckAgain domain={d} manage />}
      </div>
      <div className="flex flex-wrap gap-2">
        {state.works && <Button type="button" variant="outline" onClick={() => void window.open(`https://${d.hostname}`, "_blank", "noopener")}><ExternalLink aria-hidden />Open it</Button>}
        <Button type="button" variant="outline" onClick={() => onNavigate(home.to)}>{home.label}</Button>
        <Button type="button" variant="ghost" className="text-destructive" onClick={onRemove}>Remove…</Button>
      </div>
      <About domain={d} />
    </>
  );
}

function About({ domain: d }: { domain: AnyDomain }) {
  const by = useName(d.added_by ?? "") ?? d.added_by;
  const lead = d.redirects_here ?? [];
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-1.5" aria-label="About it">
      <h3 className="font-semibold">About it</h3>
      <Facts>
        <Fact label="Opens"><span className="wrap-anywhere">{d.application ? `${d.application}, an application` : `${d.site}, ${d.environment}`}</span></Fact>
        {d.opens === "site" && <Fact label="At this domain"><span className="wrap-anywhere">{sayHere(d)}</span></Fact>}
        <Fact label="Who can open it"><span className="wrap-anywhere">{sayOpen(d)}</span></Fact>
        {lead.length > 0 && <Fact label="Redirects to it"><ul>{lead.slice(0, FEW).map((h) => <li key={h} className="wrap-anywhere">{h}</li>)}{lead.length > FEW && <li>and {lead.length - FEW} more</li>}</ul></Fact>}
        {d.added_at && <Fact label="Added"><When at={d.added_at} />{by && ` by ${by}`}</Fact>}
      </Facts>
    </section>
  );
}
