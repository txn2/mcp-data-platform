import { useState } from "react";
import { Globe } from "lucide-react";

import { cannotBeFetched, useAddRegion, useRegionSize, type MapBounds, type MapPreset, type MapRegion, type RegionInput } from "@/api/admin/hooks/mapRegions";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { NumberField } from "@/components/ui/quantity-field";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { sameValue, saySaveFailed } from "@/lib/detail";
import { formatBytes } from "@/lib/format";
import { toast } from "@/lib/toast";
import { useDebounced } from "@/lib/useDebounced";
import { AreaMap } from "./AreaMap";
import { boundsOf, idOf, LIMITS, NO_EDGES, sayDetail, type Edges } from "./area";

interface Props {
  presets: MapPreset[];
  regions: MapRegion[];
  /** Streets are shown, so it is fetched at once. */
  on: boolean;
  onClose: () => void;
}

const PAUSE_MS = 500;
const EDGES = [
  { id: "west", label: "West edge", example: "-10.7" },
  { id: "east", label: "East edge", example: "1.8" },
  { id: "south", label: "South edge", example: "49.8" },
  { id: "north", label: "North edge", example: "60.9" },
] as const;

/** Between which edges an area makes no sense. */
function edgeProblem(id: keyof Edges, { west, south }: Edges, value: number): string {
  if (id === "east" && west !== null && value <= west) return "East has to be larger than west.";
  if (id === "north" && south !== null && value <= south) return "North has to be larger than south.";
  return "";
}

/** What is chosen so far. Without `input` it is not enough to add a region. */
function chosenOf(ready: MapPreset | undefined, own: boolean, edges: Edges, name: string): { area: MapBounds | null; said: string; input?: RegionInput } {
  if (!own) return ready ? { area: ready.bounds, said: ready.name, input: { preset: ready.id } } : { area: null, said: "" };
  const area = boundsOf(edges);
  const said = name.trim();
  return { area, said, input: area ? { id: idOf(name), name: said, bounds: area } : undefined };
}

interface PickedProps<V> {
  value: V;
  onChange: (value: V) => void;
  regions: MapRegion[];
}

function ReadyMade({ presets, regions, ...field }: PickedProps<string | null> & { presets: MapPreset[] }) {
  const items = presets.map((p) => ({ id: p.id, name: p.name, icon: Globe, reason: regions.some((r) => r.id === p.id) ? "Already in the list" : undefined }));
  return <PickOneField label="Area" required missing="Choose an area." source={{ word: ["area", "areas"], placeholder: "Search the areas", items }} {...field} />;
}

function NameField({ regions, ...field }: PickedProps<string>) {
  const problem = (v: string) => {
    if (!idOf(v)) return "Name needs at least one letter or number.";
    return regions.some((r) => r.id === idOf(v)) ? "There is a region with this name already." : "";
  };
  return <TextField label="Name" required missing="Type a name." max={80} example="Sales area north" check={problem} help={`People see it here only. The file is called ${idOf(field.value) || "sales-area-north"}.`} {...field} />;
}

const EdgeFields = ({ edges, onChange }: { edges: Edges; onChange: (edges: Edges) => void }) => (
  <div className="grid grid-cols-2 gap-x-4 gap-y-5">
    {EDGES.map((e) => (
      <NumberField key={e.id} label={e.label} required decimals plain {...LIMITS[e.id]} example={e.example} value={edges[e.id]} onChange={(n) => onChange({ ...edges, [e.id]: n })} also={(n) => edgeProblem(e.id, edges, n)} />
    ))}
  </div>
);

/** A part of the world to keep streets of: a ready-made one, or one that is drawn. */
export function RegionSheet({ presets, regions, on, onClose }: Props) {
  const [own, setOwn] = useState(false);
  const [preset, setPreset] = useState<string | null>(null);
  const [edges, setEdges] = useState<Edges>(NO_EDGES);
  const [name, setName] = useState("");
  const add = useAddRegion();
  const { area, said, input } = chosenOf(own ? undefined : presets.find((p) => p.id === preset), own, edges, name);
  const submit = async () => {
    if (!input) return;
    try {
      await add.mutateAsync(input);
    } catch {
      return;
    }
    toast({ text: `${said} is added${on ? ". It is fetched now" : ". It is fetched when maps are on"}` });
    onClose();
  };
  return (
    <Sheet
      open
      kind="side"
      onClose={onClose}
      title="Add a region"
      dirty={!sameValue([preset, name, edges], [null, "", NO_EDGES])}
      busy={add.isPending}
      failure={add.error ? saySaveFailed(add.error) : ""}
      onSubmit={() => void submit()}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={add.isPending && "Adding…"}>Add</Button></>}
    >
      <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
        <RadioField
          label="Which part of the world"
          value={own ? "own" : "ready"}
          onChange={(v) => setOwn(v === "own")}
          options={[{ value: "ready", label: "A ready-made area", help: "A country or a continent." }, { value: "own", label: "Your own area", help: "Draw it on the map, or type its edges." }]}
        />
        {!own && <ReadyMade presets={presets} regions={regions} value={preset} onChange={setPreset} />}
        {!own && area && <AreaMap key={preset} area={area} />}
        {own && (
          <>
            <AreaMap area={area} onDraw={setEdges} />
            <EdgeFields edges={edges} onChange={setEdges} />
            <NameField value={name} onChange={setName} regions={regions} />
          </>
        )}
        <Size area={area} />
      </div>
    </Sheet>
  );
}

const sayWait = (bytes: number) => {
  if (bytes > 20 * 1024 ** 3) return "This takes hours to fetch.";
  return bytes > 1024 ** 3 ? "This takes a while to fetch." : "This is fetched in a few minutes.";
};

/** What the area costs in room and time, worked out by the server as soon as there is one. */
function Size({ area }: { area: MapBounds | null }) {
  const settled = useDebounced(area && JSON.stringify(area), PAUSE_MS);
  const size = useRegionSize(settled === null ? null : (JSON.parse(settled) as MapBounds));
  if (!area) return null;
  const waiting = size.isFetching || settled !== JSON.stringify(area);
  return (
    <div className="grid gap-0.5">
      <span className="font-semibold">Size</span>
      <div role="status">
        {waiting && "Working out the size…"}
        {!waiting && size.isError && <NoSize why={size.error} onAgain={() => void size.refetch()} />}
        {!waiting && size.data && (
          <>
            <b>About {formatBytes(size.data.size_bytes)}</b>
            <p className="text-xs text-muted-foreground">With {sayDetail(size.data.max_zoom)} (detail {size.data.max_zoom}). {sayWait(size.data.size_bytes)}</p>
          </>
        )}
      </div>
    </div>
  );
}

function NoSize({ why, onAgain }: { why: Error; onAgain: () => void }) {
  return (
    <>
      <span className="text-destructive">The size could not be worked out. {why.message}</span> <Button type="button" variant="link" className="px-1" onClick={onAgain}>Try again</Button>
      {!cannotBeFetched(why) && <p className="text-xs text-muted-foreground">You can add the region all the same.</p>}
    </>
  );
}
