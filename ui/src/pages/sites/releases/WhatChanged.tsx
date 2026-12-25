import { useState } from "react";
import { ChevronDown, Package } from "lucide-react";

import { findReleases, type ChangedFile, type ReleaseRow } from "@/api/sites/releases";
import type { Site } from "@/api/sites/site";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import type { PickSource } from "@/lib/picker";
import { sayCount, sayWhen } from "@/lib/values";
import { FormSheet } from "../FormSheet";
import type { Navigate } from "../words";
import { ChangedFiles } from "./ChangedFiles";
import { FileChangeSheet } from "./FileChangeSheet";
import { CHANGE_WORDS } from "./sayRelease";

/** What a release changed, compared with the one before it or with any other. */
export function WhatChanged({ site, release: r, compare, onCompare, choosing, onChoosing, onNavigate }: {
  site: Site;
  release: ReleaseRow;
  /** The release the address asks to compare with. */
  compare?: number;
  onCompare: (from?: number) => void;
  choosing: boolean;
  onChoosing: (open: boolean) => void;
  onNavigate: Navigate;
}) {
  const [shown, setShown] = useState<ChangedFile | null>(null);
  const from = compare ?? (r.base || r.number - 1);
  const here = site.environments.filter((e) => e.release === from).map((e) => e.name);
  const compared = <Button type="button" variant="outline" wrap onClick={() => onChoosing(true)}>Compared with release {sayCount(from)}{here.length > 0 && ` (${here.join(", ")})`}<ChevronDown aria-hidden /></Button>;
  return (
    <SectionCard title="What changed" action={from > 0 ? compared : undefined}>
      {from > 0
        ? <ChangedFiles key={from} site={site.name} to={r.number} from={from} words={CHANGE_WORDS} none="Both releases have the same files. Only the note is different." failed="Choose another release to compare with." link={(f) => <Button type="button" variant="link" wrap className="-ml-1 px-1 text-left" onClick={() => setShown(f)}><span className="wrap-anywhere">{f.path}</span></Button>} />
        : <p>This is the first release, so there is nothing to compare it with.</p>}
      {choosing && <CompareSheet site={site} number={r.number} from={compare} onClose={() => onChoosing(false)} onDone={(n) => { onCompare(n === (r.base || r.number - 1) ? undefined : n); onChoosing(false); }} />}
      {shown && <FileChangeSheet site={site.name} file={shown} from={from} to={r.number} onClose={() => setShown(null)} onNavigate={onNavigate} />}
    </SectionCard>
  );
}

function sourceOf(site: Site, number: number): PickSource {
  const place = (r: ReleaseRow) => (r.served_in.length > 0 ? `In ${r.served_in.join(" and ")}` : "Other releases");
  return {
    word: ["release", "releases"],
    placeholder: "Search by number, note or person",
    search: async (text) => {
      const { items, total } = await findReleases(site.name, text);
      const others = items.filter((r) => r.number !== number);
      const sorted = [...others.filter((r) => r.served_in.length > 0), ...others.filter((r) => r.served_in.length === 0)];
      return { items: sorted.map((r) => ({ id: String(r.number), name: `Release ${sayCount(r.number)}`, detail: `${r.note.trim().slice(0, 90) || "No note"}, ${sayWhen(new Date(r.created_at))}`, group: place(r), icon: Package })), total: total - (items.length - others.length) };
    },
  };
}

function CompareSheet({ site, number, from, onClose, onDone }: { site: Site; number: number; from?: number; onClose: () => void; onDone: (from: number) => void }) {
  const [picked, setPicked] = useState<string | null>(from ? String(from) : null);
  return (
    <FormSheet title="Compare with another release" about={`Release ${sayCount(number)}`} act="Compare" acting="Comparing…" fault="The releases were not compared" dirty={false} busy={false} onSubmit={() => picked && onDone(Number(picked))} onClose={onClose}>
      <PickOneField label="Release" required missing="Choose a release." source={sourceOf(site, number)} known={picked ? [{ id: picked, name: `Release ${sayCount(Number(picked))}`, icon: Package }] : []} value={picked} onChange={setPicked} />
    </FormSheet>
  );
}
