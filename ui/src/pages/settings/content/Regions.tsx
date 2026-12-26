import { useRef, useState } from "react";
import { Globe, Plus } from "lucide-react";

import { useDeleteRegion, useRefreshRegion, type MapPreset, type MapRegion } from "@/api/admin/hooks/mapRegions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Say } from "@/components/ui/say";
import { useFocusAfter } from "@/lib/boardFocus";
import { saySaveFailed } from "@/lib/detail";
import { formatBytes } from "@/lib/format";
import { finds } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { RegionRow } from "./RegionRow";
import { RegionSheet } from "./RegionSheet";

const FIRST = 12;
const MORE = 25;

/** The parts of the world that maps have streets for. */
export function Regions({ regions, presets, on, still }: { regions: MapRegion[]; presets: MapPreset[]; on: boolean; still: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(box);
  const [adding, setAdding] = useState(false);
  const [text, setText] = useState("");
  const [limit, setLimit] = useState(FIRST);
  const [asked, setAsked] = useState<MapRegion | null>(null);
  const refresh = useRefreshRegion();
  const add = !still && <Button type="button" data-focus="add" onClick={() => setAdding(true)}><Plus aria-hidden />Add a region</Button>;
  const found = regions.filter((r) => !text.trim() || finds({ id: r.id, name: r.name, words: r.id }, text));
  const again = async (r: MapRegion) => {
    try {
      await refresh.mutateAsync(r.id);
      toast({ text: `${r.name} is fetched again.${r.archive ? " Maps use the older one until then" : ""}` });
    } catch (err) {
      toast({ text: `${r.name} was not refreshed. ${saySaveFailed(err)}` });
    }
  };
  return (
    <div ref={box}>
      {regions.length === 0 ? (
        <Say icon={Globe} title="There are no regions yet" actions={add}>A region is a part of the world. Add the ones that your maps show. Without one, maps have no streets behind them.</Say>
      ) : (
        <Card role="region" aria-label="Regions" className="@container grid grid-cols-[minmax(0,1fr)] gap-3 p-3 md:p-4">
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div>
              <h2 className="text-base font-semibold">{plural(regions.length, "region")}</h2>
              <p className="text-muted-foreground">{formatBytes(regions.reduce((sum, r) => sum + (r.archive?.size_bytes ?? 0), 0))} in all</p>
            </div>
            {add}
          </div>
          {regions.length > FIRST && <SearchInput type="search" className="max-w-100" aria-label="Search the regions" placeholder="Search the regions" value={text} onChange={(e) => { setText(e.target.value); setLimit(FIRST); }} />}
          {found.length === 0 && <p role="status">No region matches “{text.trim().slice(0, 60)}”. <Button type="button" variant="link" className="px-1" onClick={() => setText("")}>Show all</Button></p>}
          <ul aria-label="Regions">
            {found.slice(0, limit).map((r) => <RegionRow key={r.id} region={r} on={on} still={still} onRefresh={() => void again(r)} onDelete={() => setAsked(r)} />)}
          </ul>
          {found.length > limit && <div><Button type="button" variant="outline" onClick={() => setLimit(limit + MORE)}>Show {Math.min(MORE, found.length - limit)} more</Button></div>}
        </Card>
      )}
      {adding && <RegionSheet presets={presets} regions={regions} on={on} onClose={() => { focus("add"); setAdding(false); }} />}
      <Deleting region={asked} onClose={() => { focus("add"); setAsked(null); }} />
    </div>
  );
}

function Deleting({ region, onClose }: { region: MapRegion | null; onClose: () => void }) {
  const remove = useDeleteRegion();
  const last = useRef(region);
  if (region) last.current = region;
  const r = last.current;
  if (!r) return null;
  const loss = r.origin === "upload" ? "Your own file is deleted from the bucket. This cannot be undone." : "You can add it again later, and it is fetched again.";
  return (
    <ConfirmDialog
      open={region !== null}
      onOpenChange={(open) => !open && onClose()}
      title={`Delete ${r.name}?`}
      description={`Maps that show this part of the world have no streets there. ${loss}`}
      confirmLabel="Delete the region"
      cancelLabel="Keep it"
      destructive
      onConfirm={async () => {
        await remove.mutateAsync(r.id);
        toast({ text: `${r.name} is deleted` });
        onClose();
      }}
    />
  );
}
