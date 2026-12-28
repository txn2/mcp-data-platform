import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { useIsMobile } from "@/hooks/useIsMobile";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { cn } from "@/lib/utils";
import { WIDGETS, type Go, type WidgetSpec } from "../widgets/contract";
import { allowed, MOST, type Item } from "./arrangement";
import { WIDGET_ICONS } from "./icons";
import { WidgetFrame } from "./WidgetFrame";

const FULL = `Home has ${MOST} widgets. Remove one to add another.`;

/** All widgets a person can have, each with what it is and how it would look with their own content. */
export function AddWidget({ items, onAdd, onClose, onNavigate }: { items: Item[]; onAdd: (kind: string) => void; onClose: () => void; onNavigate: Go }) {
  const portal = usePortalAccess();
  const phone = useIsMobile();
  const all = WIDGETS.filter((w) => allowed(w.kind, portal));
  const [chosen, setChosen] = useState(() => all.find((w) => !items.some((it) => it.kind === w.kind)) ?? all[0]);
  const full = items.length >= MOST;
  return (
    <Sheet open onClose={onClose} title="Add widget" wide dirty={false} startAt="title" fills className="md:my-auto md:h-[min(42rem,calc(100dvh-3.5rem))]">
      <div className="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)] md:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
        <div className="overflow-y-auto px-2.5 pt-1 pb-3.5">
          {full && <p role="status" className="px-2.5 pt-3 text-muted-foreground">{FULL}</p>}
          {[...new Set(all.map((w) => w.group))].map((group) => (
            <section key={group} aria-label={group}>
              <h3 className="px-2.5 pt-3 pb-1 text-xs font-semibold text-muted-foreground">{group}</h3>
              <ul>
                {all.filter((w) => w.group === group).map((w) => (
                  <Offer key={w.kind} widget={w} chosen={!phone && w === chosen} times={items.filter((it) => it.kind === w.kind).length} full={full} onChoose={() => setChosen(w)} onAdd={() => { setChosen(w); onAdd(w.kind); }} />
                ))}
              </ul>
            </section>
          ))}
        </div>
        {!phone && chosen && (
          <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-2.5 overflow-y-auto border-l bg-background p-4">
            <p className="text-muted-foreground">Preview of {chosen.name} with its default settings</p>
            <WidgetFrame key={chosen.kind} bare on item={{ id: `preview-${chosen.kind}`, kind: chosen.kind, column: 0, width: chosen.width }} onNavigate={onNavigate} />
          </div>
        )}
      </div>
    </Sheet>
  );
}

function Offer({ widget, chosen, times, full, onChoose, onAdd }: { widget: WidgetSpec; chosen: boolean; times: number; full: boolean; onChoose: () => void; onAdd: () => void }) {
  const Icon = WIDGET_ICONS[widget.icon]!;
  return (
    <li className={cn("flex items-center gap-1.5 rounded-md pr-1.5", chosen ? "bg-selected" : "hover:bg-accent")}>
      <Button type="button" variant="ghost" aria-pressed={chosen} onClick={onChoose} className="h-auto min-w-0 flex-1 items-start justify-start gap-2.5 px-2.5 py-2 text-left font-normal whitespace-normal hover:bg-transparent">
        <Icon aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
        <span className="grid min-w-0"><span className="font-semibold">{widget.name}</span><span className="text-sm text-muted-foreground">{widget.about}</span></span>
      </Button>
      {times > 0 && <span className="shrink-0 text-xs whitespace-nowrap text-muted-foreground">On Home{times > 1 && ` ${times} times`}</span>}
      <Button type="button" variant="outline" aria-label={`Add ${widget.name}`} reason={full ? FULL : undefined} onClick={onAdd}>Add</Button>
    </li>
  );
}
