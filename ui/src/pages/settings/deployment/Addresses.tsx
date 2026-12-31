import { useState } from "react";

import type { IntegrationItem } from "@/api/admin/hooks/integrations";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import type { Tone } from "@/lib/status";
import { plural } from "@/lib/values";
import { Shortened } from "../section/Shortened";
import { addressesFound, sayFor, sayStates } from "./routing";

const STATES: Record<IntegrationItem["status"], { word: string; tone: Tone }> = {
  ready: { word: "Ready", tone: "ok" },
  pending: { word: "Waiting for the automation", tone: "wait" },
  failed: { word: "Failed", tone: "bad" },
};

const stateOf = (i: IntegrationItem) => (i.pending_since ? { word: "Waiting", tone: i.overdue ? "bad" : "wait" } as const : STATES[i.status]);

const SEARCHED_FROM = 6;

/** Every address of a site or an application, and whether the network knows it. Those with a problem come first. */
export function Addresses({ items, failed }: { items: IntegrationItem[]; /** The last run failed, so every address counts marked as failed. */ failed: boolean }) {
  const [text, setText] = useState("");
  const [only, setOnly] = useState(false);
  if (items.length === 0) return <Card role="region" aria-label="Addresses" className="grid gap-2 p-3 md:p-4"><h2 className="text-base font-semibold">Addresses</h2><p>No sites or applications have an address yet.</p></Card>;
  const bad = items.filter((i) => i.status === "failed").length;
  const fits = addressesFound(items, text, only);
  return (
    <Card role="region" aria-label="Addresses" className="@container grid grid-cols-[minmax(0,1fr)] gap-3 p-3 md:p-4">
      <div><h2 className="text-base font-semibold">{plural(items.length, "address", "addresses")}</h2><p className="text-xs text-muted-foreground">{sayStates(items)}</p></div>
      {items.length >= SEARCHED_FROM && (
        <div className="flex flex-wrap gap-2">
          <SearchInput type="search" className="max-w-100 flex-[1_1_14rem]" aria-label="Search addresses" placeholder="Search by address or site" value={text} onChange={(e) => setText(e.target.value)} />
          {bad > 0 && bad < items.length && <Button type="button" variant="outline" aria-pressed={only} onClick={() => setOnly(!only)}>Failed only</Button>}
        </div>
      )}
      {fits.length === 0 && <p role="status">No addresses match{text.trim() ? ` “${text.trim().slice(0, 60)}”` : ""}.</p>}
      <Shortened key={`${text} ${only}`} items={fits} first={10} step={25}>
        {(shown) => (
          <ul>
            {shown.map((i) => (
              <li key={i.key} aria-label={i.key} className="grid gap-x-4 gap-y-1 border-t py-2 wrap-anywhere last:pb-0 @2xl:grid-cols-2">
                <div className="min-w-0"><b className="font-medium">{i.key}</b><p className="text-xs text-muted-foreground">{sayFor(i)}</p></div>
                <div className="grid min-w-0 content-start justify-items-start gap-0.5"><Status {...stateOf(i)} /><Said item={i} failed={failed} /></div>
              </li>
            ))}
          </ul>
        )}
      </Shortened>
    </Card>
  );
}

/** What the automation said of an address, and since when one waits. */
function Said({ item: i, failed }: { item: IntegrationItem; failed: boolean }) {
  if (i.status !== "pending") return <Message text={failed ? "The automation failed" : i.message} />;
  if (!i.pending_since) return null;
  return <><Message text={i.message} /><p className="text-xs text-muted-foreground">Waiting since <When at={i.pending_since} /></p></>;
}

const LONG = 140;

/** What the automation said of one address. */
function Message({ text }: { text?: string }) {
  const [all, setAll] = useState(false);
  if (!text) return null;
  const long = text.length > LONG;
  return (
    <p className="text-xs text-muted-foreground">
      {long && !all ? `${text.slice(0, LONG)}…` : text}
      {long && <Button type="button" variant="link" size="sm" className="px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show more"}</Button>}
    </p>
  );
}
