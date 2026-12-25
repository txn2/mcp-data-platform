import { useMemo, useState, type ReactNode } from "react";
import { ChevronDown, ChevronUp, Waypoints, X } from "lucide-react";

import type { WebNode } from "@/api/portal/hooks/knowledgeWeb";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { PickOneField } from "@/components/ui/picker";
import { useIsMobile } from "@/hooks/useIsMobile";
import type { PickItem, PickSource } from "@/lib/picker";
import { sayCount } from "@/lib/values";
import { usePageTagSource } from "../pages/usePageTagSource";
import { kindOfRef, KINDS, OTHER } from "../parts/refKinds";
import { countKinds, narrowed } from "./drawn";
import { itemSource } from "./itemSource";
import type { Graph } from "./useGraph";

const SHOW = [{ value: "around" as const, label: "Around one item", text: "Around one item" }, { value: "all" as const, label: "Everything", text: "Everything" }];
const STEPS = ["1", "2", "3"].map((n) => ({ value: n, label: n, text: n }));

const Labeled = ({ label, children }: { label: string; children: ReactNode }) => <div className="grid content-start gap-1"><span aria-hidden className="font-medium">{label}</span>{children}</div>;

/** The chosen item. Its name is known once it was read. */
const pickedOf = (ref: string, node: WebNode | undefined): PickItem[] => (ref ? [{ id: ref, name: node?.name ?? "The item of this link", icon: (KINDS[kindOfRef(ref)] ?? OTHER).icon }] : []);

/** An item by its name. The other end of a way cannot be chosen twice. */
function ItemField({ label, node, value, other, onPick }: { label: string; node?: WebNode; value: string; other?: { ref: string; why: string }; onPick: (ref: string) => void }) {
  const source = useMemo(() => itemSource((ref) => (other && ref === other.ref ? other.why : undefined)), [other]);
  return <PickOneField label={label} required missing="Choose an item." className="min-w-0 flex-[1_1_16rem] md:max-w-sm" source={source} value={value || null} known={pickedOf(value, node)} onChange={(ref) => onPick(ref ?? "")} />;
}

/** The two ends of a way, or the one item in the middle. */
function Ends({ graph: { view, middle, end, go } }: { graph: Graph }) {
  const { around, to } = view;
  const starts = useMemo(() => (around ? { ref: around, why: "The way starts here" } : undefined), [around]);
  const ends = useMemo(() => (to ? { ref: to, why: "The way ends here" } : undefined), [to]);
  if (view.show !== "way") return <ItemField label="In the middle" node={middle} value={around} onPick={(ref) => go({ around: ref })} />;
  return (
    <>
      <ItemField label="From" node={middle} value={around} other={ends} onPick={(ref) => go({ around: ref })} />
      <ItemField label="To" node={end} value={to} other={starts} onPick={(ref) => go({ to: ref })} />
    </>
  );
}

function Only({ graph: { view, data, go } }: { graph: Graph }) {
  const choices = [["alone", "Not connected to anything", data?.alone], ["deleted", "Deleted", data?.deleted]] as const;
  return (
    <div role="group" aria-label="Show only" className="flex flex-wrap gap-2">
      {choices.map(([value, label, count = 0]) => {
        const on = view.only === value;
        return <Button key={value} type="button" variant="outline" aria-pressed={on} disabled={!on && count === 0} className="aria-pressed:bg-selected aria-pressed:text-link" onClick={() => go({ only: on ? "" : value })}>{label} <span className="font-normal">{sayCount(count)}</span></Button>;
      })}
    </div>
  );
}

const NO_TAGS: PickSource["create"] = undefined;

/** Pages with one tag, and what belongs to them. */
function TagField({ graph: { view, go } }: { graph: Graph }) {
  const tags = usePageTagSource();
  const source = useMemo(() => ({ ...tags, placeholder: "All tags", create: NO_TAGS }), [tags]);
  return <PickOneField label="With the tag" className="min-w-0 flex-[1_1_12rem] md:max-w-xs" source={source} value={view.tag || null} known={view.tag ? [{ id: view.tag, name: view.tag }] : []} onChange={(tag) => go({ tag: tag ?? "" })} />;
}

/** Each kind with its picture, name and number: the legend, and the way to leave a kind out. */
function Kinds({ graph: { view, data, go } }: { graph: Graph }) {
  const phone = useIsMobile();
  const [open, setOpen] = useState(false);
  const kinds = useMemo(() => countKinds(data ? narrowed(data, view.show === "all" ? view.only : "") : []), [data, view.show, view.only]);
  if (kinds.length === 0) return null;
  const { off } = view;
  const shown = kinds.filter((k) => !off.includes(k.kind)).length;
  const turn = (kind: string) => go({ off: off.includes(kind) ? off.filter((k) => k !== kind) : [...off, kind] });
  return (
    <>
      {phone && <Button type="button" variant="outline" aria-expanded={open} onClick={() => setOpen(!open)}>Kinds: {shown < kinds.length ? `${shown} of ${kinds.length}` : "all"}{open ? <ChevronUp aria-hidden /> : <ChevronDown aria-hidden />}</Button>}
      {(!phone || open) && (
        <div role="group" aria-label="Kinds that are shown" className="flex flex-wrap gap-2">
          {kinds.map(({ kind, count }) => {
            const { many, icon: Icon } = KINDS[kind] ?? OTHER;
            return <Button key={kind} type="button" variant="outline" aria-pressed={!off.includes(kind)} className="aria-pressed:border-link aria-pressed:bg-selected" onClick={() => turn(kind)}><Icon aria-hidden />{many} <span className="font-normal text-muted-foreground">{sayCount(count)}</span></Button>;
          })}
          {off.length > 0 && <Button type="button" variant="link" onClick={() => go({ off: [] })}>All kinds</Button>}
        </div>
      )}
    </>
  );
}

/** Choices about what is drawn: they all go to the address. */
export function GraphControls({ graph }: { graph: Graph }) {
  const { view, middle, go } = graph;
  const isWay = view.show === "way";
  return (
    <Card className="grid grid-cols-[minmax(0,1fr)] gap-3 p-3.5">
      <div className="flex flex-wrap items-start gap-x-4 gap-y-3 max-md:grid max-md:grid-cols-[minmax(0,1fr)]">
        <Labeled label="Show"><SegmentedControl label="Show" value={isWay ? "around" : view.show} onChange={(show) => go({ show, to: "", only: "", off: [] })} options={SHOW} /></Labeled>
        {view.show === "all" ? <TagField graph={graph} /> : <Ends graph={graph} />}
        {view.show === "around" && <Labeled label="Steps away"><SegmentedControl label="Steps away" value={String(view.steps)} onChange={(steps) => go({ steps: Number(steps) })} options={STEPS} /></Labeled>}
        {view.show === "all" && <Labeled label="Only"><Only graph={graph} /></Labeled>}
      </div>
      <div className="flex flex-wrap items-center gap-2 empty:hidden">
        {!isWay && <Kinds graph={graph} />}
        {view.show === "around" && middle && <Button type="button" variant="link" onClick={() => go({ show: "way", off: [] })}><Waypoints aria-hidden />Find the way to something else…</Button>}
        {isWay && <Button type="button" variant="link" onClick={() => go({ show: "around", to: "" })}><X aria-hidden />Leave the way</Button>}
      </div>
    </Card>
  );
}
