import { useState } from "react";

import type { EndpointNumbers, EndpointSettings, RefusalReason } from "@/api/automations/endpoints";
import { Button } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { Fact, Facts } from "@/components/ui/values";
import { formatShare } from "@/lib/chart";
import { formatBytes } from "@/lib/format";
import { plural, sayCount } from "@/lib/values";
import { sayCaller } from "./endpointWords";

// What was turned away before the automation ran, and the rules that did so.

interface Reason {
  name: string;
  say: (s: EndpointSettings) => string;
  /** The setting that decides it. */
  change?: string;
}

const REASON: Record<RefusalReason, Reason> = {
  caller_rate_limit: { name: "Too many requests from one caller", say: (s) => `More than ${sayCount(s.caller_rate_limit)} in a minute.`, change: "the limit for one caller" },
  ip_rate_limit: { name: "Too many requests from one internet address", say: (s) => `More than ${sayCount(s.ip_rate_limit)} in a minute.`, change: "the limit for one internet address" },
  rate_limit: { name: "Too many requests in total", say: (s) => `More than ${sayCount(s.rate_limit)} in a minute, from all callers together.`, change: "the limit for all callers" },
  body_limit: { name: "Too much data in one request", say: (s) => `More than ${formatBytes(s.max_body_bytes)}.`, change: "the limit for the size" },
  credential: { name: "No valid sign-in or API key", say: () => "The key was missing, wrong or expired, or the person was not signed in." },
  caller: { name: "Caller has no access", say: () => "The person or API key is known, but is not on the list of this endpoint.", change: "who can call it" },
  bot_check: { name: "Failed the bot check", say: () => "Most of these are automatic programs.", change: "the bot check" },
  origin: { name: "Called from a website that is not allowed", say: () => "A browser asked for permission first, and the website is not on the list.", change: "the list of websites" },
};

export function Refusals({ of: { refusals, settings, now }, period, onSettings }: { of: EndpointNumbers; period: string; onSettings: () => void }) {
  return (
    <DocumentCard title="Refused requests" sub={`${period}. The automation did not run for them.`}>
      {refusals.length === 0 && <p className="text-muted-foreground">No request was refused in this time.</p>}
      <ul className="divide-y">
        {refusals.map(({ reason, count }) => {
          const { name, say, change } = REASON[reason] ?? { name: "Another reason", say: () => "" };
          return (
            <li key={reason} className="grid grid-cols-[minmax(0,1fr)_auto_4.5rem] items-center gap-x-3 py-2.5">
              <span>
                <b className="block font-semibold">{name}</b>
                <span className="text-xs text-muted-foreground">{say(settings)}</span>
              </span>
              <span className="text-right tabular-nums"><b className="block font-semibold">{sayCount(count)}</b><span className="text-xs text-muted-foreground">{formatShare(count, now.refused || count)}</span></span>
              {change ? <Button type="button" variant="link" className="justify-end px-0" aria-label={`Change ${change}`} onClick={onSettings}>Change…</Button> : <span />}
            </li>
          );
        })}
      </ul>
    </DocumentCard>
  );
}

function Callers({ callers }: { callers: string[] }) {
  const [all, setAll] = useState(false);
  if (callers.length === 0) return <>Only administrators</>;
  return (
    <>
      <ul>{(all ? callers : callers.slice(0, 5)).map((c) => <li key={c}>{sayCaller(c)}</li>)}<li>Administrators</li></ul>
      {callers.length > 5 && <Button type="button" variant="link" className="px-0" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${callers.length + 1}`}</Button>}
    </>
  );
}

const who = ({ endpoint: { access, callers, bot_check } }: EndpointNumbers): React.ReactNode =>
  ({
    authenticated: () => <Callers callers={callers} />,
    public: () => "Everyone who knows the address",
    application: () => "People who signed in through the application of this automation, and programs with a token that it accepts",
    bot_check: () => `Everyone who passes the bot check${bot_check ? ` “${bot_check}”` : ""}`,
  })[access]();

export function Rules({ of, onSettings }: { of: EndpointNumbers; onSettings: () => void }) {
  const { settings: s, endpoint } = of;
  return (
    <DocumentCard title="Access and limits" tools={<Button type="button" variant="outline" aria-label="Change access and limits" onClick={onSettings}>Change…</Button>}>
      <Facts>
        <Fact label="Who can call it">{who(of)}</Fact>
        <Fact label="One request may take">{plural(s.timeout_seconds, "second")}</Fact>
        <Fact label="One request may send">{formatBytes(s.max_body_bytes)}</Fact>
        <Fact label="Requests in a minute, from all">{sayCount(s.rate_limit)}</Fact>
        {endpoint.access === "authenticated" && <Fact label="Requests in a minute, from one caller">{sayCount(s.caller_rate_limit)}</Fact>}
        <Fact label="Requests in a minute, from one internet address">{s.ip_rate_limit ? sayCount(s.ip_rate_limit) : "No limit"}</Fact>
      </Facts>
      <p className="text-xs text-muted-foreground">If the portal runs on several servers, each one counts requests on its own.</p>
    </DocumentCard>
  );
}
