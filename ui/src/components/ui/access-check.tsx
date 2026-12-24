import type { ReactNode } from "react";
import { Ban, CircleCheck, IdCard, X } from "lucide-react";

import type { AccessReason } from "@/lib/access";
import type { PickItem, PickSource } from "@/lib/picker";
import { cn } from "@/lib/utils";
import { AccessLine } from "./access-row";
import { Button, IconButton } from "./button";
import { PickOneField } from "./picker";
import { Loading, NotLoaded } from "./say";
import { ItemLink, KindPicture } from "./values";

const CARD = "grid w-full min-w-0 grid-cols-[minmax(0,1fr)] gap-3 rounded-md border bg-card p-3.5";

export interface AccessVerdict {
  opens: boolean;
  /** They may change it as well. */
  changes?: boolean;
  reasons: AccessReason[];
}

/** "Can they open it?": yes or no for one person and one thing, with every reason. */
export function AccessCheck({ source, onItem, ...found }: {
  /** The person's name. */
  who: string;
  source: PickSource;
  item: PickItem | null;
  onItem: (item: PickItem | null) => void;
  /** Undefined while it is looked up. */
  verdict?: AccessVerdict;
  failed?: boolean;
  onRetry?: () => void;
  /** Offered when they cannot open it. */
  onShare?: (item: PickItem) => void;
}) {
  const { item } = found;
  return (
    <section className={CARD}>
      <h3 className="text-base font-semibold">Can they open it?</h3>
      <PickOneField label="Item" required help="Anything in the portal." source={source} value={item?.id ?? null} known={item ? [item] : undefined} onChange={(_, chosen) => onItem(chosen)} />
      <Found {...found} />
    </section>
  );
}

interface FoundProps {
  who: string;
  item: PickItem | null;
  verdict?: AccessVerdict;
  failed?: boolean;
  onRetry?: () => void;
  onShare?: (item: PickItem) => void;
}

function Found({ who, item, verdict, failed, onRetry, onShare }: FoundProps) {
  if (!item) return <p className="text-xs text-muted-foreground">Select an item to see whether this person can open it and why.</p>;
  if (failed) return <NotLoaded small what="The answer" onRetry={onRetry} />;
  if (!verdict) return <Loading label="Looking"><div className="h-20 rounded-md bg-muted" /></Loading>;
  return verdict.opens ? <Yes who={who} item={item} verdict={verdict} /> : <No who={who} item={item} onShare={onShare} />;
}

const ANSWER = "grid min-w-0 justify-items-start gap-1.5 rounded-md border px-3 py-2.5 wrap-anywhere";
const SIGN = "mr-1 inline size-4 align-text-bottom";

function Yes({ who, item, verdict: { changes, reasons } }: { who: string; item: PickItem; verdict: AccessVerdict }) {
  return (
    <div role="status" className={cn(ANSWER, "border-ok")}>
      <p><CircleCheck aria-hidden className={cn(SIGN, "text-ok")} /><b>Yes.</b> <bdi>{who}</bdi> {changes ? "can change" : "can open"} “<bdi>{item.name}</bdi>”.</p>
      <ul className="grid list-disc gap-1 pl-5">{reasons.map((r) => <li key={`${r.what}/${r.name}`}>{r.what} {r.href ? <ItemLink name={r.name} href={r.href} onOpen={r.onOpen} /> : <bdi>{r.name}</bdi>}</li>)}</ul>
      {reasons.length > 1 && <p className="text-xs text-muted-foreground">Taking one of these away is not enough. {reasons.length === 2 ? "The other still opens it." : "The others still open it."}</p>}
    </div>
  );
}

function No({ who, item, onShare }: { who: string; item: PickItem; onShare?: (item: PickItem) => void }) {
  return (
    <div role="status" className={ANSWER}>
      <p><Ban aria-hidden className={cn(SIGN, "text-muted-foreground")} /><b>No.</b> <bdi>{who}</bdi> cannot open “<bdi>{item.name}</bdi>”.</p>
      <p className="text-xs text-muted-foreground">Nobody shared it with them, and none of their personas or projects includes it.</p>
      {onShare && <Button type="button" variant="outline" onClick={() => onShare(item)}>Share it with them</Button>}
    </div>
  );
}

export interface HeldPersona {
  name: string;
  /** "From your sign-in system: role data-analysts" */
  from: ReactNode;
  /** Set where it was given here, and the reader may take it away. */
  onTake?: () => void;
}

/** What one person can open and use altogether, and the personas it comes from. */
export function AccessSummary({ who, items, tools, ofTools, personas }: { who: string; items: number; tools: number; ofTools: number; personas: HeldPersona[] }) {
  const n = (x: number) => x.toLocaleString("en-US");
  return (
    <section className={CARD}>
      <h3 className="text-base font-semibold">In short</h3>
      <p className="text-base wrap-anywhere">
        <b><bdi>{who}</bdi></b> {personas.length ? <>can open <b>{n(items)} {items === 1 ? "item" : "items"}</b> and use <b>{n(tools)} of {n(ofTools)} tools</b>.</> : "can open only what someone shares with them."}
      </p>
      <div>
        <h4 className="text-xs font-semibold">Personas <span className="font-normal text-muted-foreground">{personas.length}</span></h4>
        <ul hidden={personas.length === 0}>
          {personas.map((p) => (
            <li key={p.name} className="flex items-center border-b last:border-b-0">
              <div className="min-w-0 flex-1"><AccessLine picture={<KindPicture icon={IdCard} size="large" />} name={<bdi>{p.name}</bdi>} detail={p.from} /></div>
              {p.onTake && <IconButton label={`Take ${p.name} away`} onClick={p.onTake}><X aria-hidden /></IconButton>}
            </li>
          ))}
        </ul>
        <p className="mt-1.5 text-xs text-muted-foreground">{personas.length ? "Permissions from all personas are combined." : "None yet. Without one, no tool can be used."}</p>
      </div>
    </section>
  );
}
