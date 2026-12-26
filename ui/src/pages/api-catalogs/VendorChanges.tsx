import { useState } from "react";
import { ChevronDown, ChevronRight, RefreshCw } from "lucide-react";

import type { ApiDescription, OneCatalog } from "@/api/admin/hooks/apiCatalogs";
import { useLookForChanges, useVendorChanges, type APIChange, type VendorLook } from "@/api/admin/hooks/apiChanges";
import { useName } from "@/api/portal/hooks/names";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { IN_LINE } from "@/components/ui/in-text";
import { Status } from "@/components/ui/status";
import { Fact, Facts, When } from "@/components/ui/values";
import type { Tone } from "@/lib/status";
import { toast } from "@/lib/toast";
import { sayWhen } from "@/lib/values";
import { Few, Loaded } from "@/pages/connections/parts";
import { ChangeReport, sayCounts, sayVersions } from "./ChangeReport";
import { sayEvery, sayNext } from "./words";

const CAME_TO: Record<APIChange["status"], { word: string; tone: Tone }> = {
  applied: { word: "Used", tone: "ok" },
  discarded: { word: "Turned down", tone: "off" },
  reported: { word: "Only reported", tone: "off" },
  superseded: { word: "Replaced by a newer one", tone: "off" },
  pending: { word: "Waits", tone: "warn" },
};

function sayLook(look: VendorLook, waited: boolean): string {
  if (!look.change) return waited ? "Nothing else changed. One change still waits for you." : "Nothing changed";
  if (look.change.status === "pending") return "The vendor changed something. Decide whether to use it.";
  if (look.change.status === "reported") return "The vendor changed something. The description here stays as it is.";
  return "The vendor changed something. The new description is in use.";
}

/** Looks for changes now, and says what was found. */
export function useLook(catalog: OneCatalog, d: ApiDescription) {
  const look = useLookForChanges(catalog.id);
  return {
    looking: look.isPending,
    start: () => look.mutate(d.name, {
      onSuccess: (found) => toast({ text: d.format === "graphql" && !found.not_modified ? "The description was read again. The portal cannot say what changed in this format." : sayLook(found, Boolean(d.waiting)) }),
      onError: (e) => toast({ text: `The look failed: ${e.message}. Connections keep the description they have.` }),
    }),
  };
}

const watched = ({ source, looks }: ApiDescription) => source === "url" || Boolean(looks?.vendor_url);

function whenChanged({ source, format, looks }: ApiDescription): string {
  if (source !== "url") return "The portal tells you. The description here stays.";
  return format !== "graphql" && looks?.ask_first ? "The portal asks first" : "The new one is used at once";
}

const NextLook = ({ at }: { at?: string }) => (at ? <>. Next: {sayNext(at)}.</> : null);
const LastLook = ({ looks }: Pick<ApiDescription, "looks">) => (looks?.last ? <><When at={looks.last} className={IN_LINE} />{looks.error && ", it failed"}</> : <>Not yet</>);

function How({ description: d }: { description: ApiDescription }) {
  const every = d.looks?.every_seconds ?? 0;
  if (!watched(d)) return <Facts><Fact label="Looks for changes">{d.format === "graphql" ? "Not possible for this format" : "No. The portal does not know where the vendor publishes it."}</Fact></Facts>;
  return (
    <Facts>
      {d.looks?.vendor_url && <Fact label="Web address"><span className="wrap-anywhere">{d.looks.vendor_url}</span></Fact>}
      <Fact label="Looks for changes">{sayEvery(every)}{every === 0 ? ", only when you do it." : <NextLook at={d.looks?.next} />}</Fact>
      <Fact label="Last look"><LastLook looks={d.looks} /></Fact>
      <Fact label="When it changed">{whenChanged(d)}</Fact>
    </Facts>
  );
}

function Earlier({ change, go }: { change: APIChange; go: (path: string) => void }) {
  const [open, setOpen] = useState(false);
  const by = useName(change.decided_by) ?? change.decided_by;
  const { word, tone } = CAME_TO[change.status];
  const Sign = open ? ChevronDown : ChevronRight;
  const said = [sayVersions(change.report), sayCounts(change.report)].filter(Boolean).join(": ") || "Only the version number changed";
  const who = by ? `, by ${by}` : change.status === "applied" && ", by itself";
  return (
    <li className="border-b py-1 last:border-b-0">
      <Button type="button" variant="ghost" wrap aria-expanded={open} className="h-auto w-full justify-start gap-2 px-1 py-1.5 text-left font-normal" onClick={() => setOpen(!open)}>
        <Sign aria-hidden className="size-4 shrink-0 self-start" />
        <span className="min-w-0 flex-1 wrap-anywhere">{said}<span className="block text-muted-foreground">{sayWhen(new Date(change.decided_at ?? change.created_at))}{who}</span></span>
        <Status word={word} tone={tone} className="shrink-0" />
      </Button>
      {open && <div className="py-2 pl-7"><ChangeReport report={change.report} go={go} /></div>}
    </li>
  );
}

const FEW = 5;

/** How the portal keeps up with the vendor, and what it found before. */
export function VendorChanges({ catalog, description: d, canChange, go }: { catalog: OneCatalog; description: ApiDescription; canChange: boolean; go: (path: string) => void }) {
  const look = useLook(catalog, d);
  const compared = d.format !== "graphql" && watched(d);
  const changes = useVendorChanges(catalog.id, d.name, compared);
  if (d.source === "portal") return null;
  const button = canChange && watched(d) && <Button type="button" variant="outline" busy={look.looking && "Looking…"} onClick={look.start}><RefreshCw aria-hidden />Look now</Button>;
  return (
    <SectionCard title="Changes by the vendor" action={button}>
      <div className="grid gap-3">
        <How description={d} />
        {compared && (
          <Loaded from={changes} what="The earlier changes">
            {({ changes: all }) => {
              const earlier = all.filter((c) => c.status !== "pending");
              if (earlier.length === 0) return <p className="text-muted-foreground">No changes were found yet.</p>;
              return <section aria-label="Earlier changes"><h3 className="font-semibold">Earlier changes</h3><Few items={earlier} few={FEW} idOf={(c) => c.id}>{(c) => <Earlier change={c} go={go} />}</Few></section>;
            }}
          </Loaded>
        )}
      </div>
    </SectionCard>
  );
}
