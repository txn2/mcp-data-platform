import { useState } from "react";

import { usePlacedAssets, type PageSection, type PlacedAsset } from "@/api/portal/hooks/collectionList";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { NotLoaded } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { useSeen } from "../parts/useSeen";
import { AssetCard, type CardActs } from "./AssetCard";
import { gridOf, titleOf, type PictureSize } from "./sizes";

const FIRST = 12;

/** The start of a long text, cut between two paragraphs. */
export function startOfText(text: string, most: number): string {
  if (text.length <= most) return text;
  const at = text.lastIndexOf("\n\n", most);
  return at > most / 3 ? text.slice(0, at) : `${text.slice(0, most).replace(/\s+\S*$/, "")}…`;
}

/** Text that somebody wrote over their assets. A long one is folded. */
export function Written({ text, most, whole }: { text: string; most: number; whole: string }) {
  const [all, setAll] = useState(false);
  const long = text.length > most * 1.3;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-1">
      <div className="w-full max-w-[78ch] min-w-0"><MarkdownRenderer content={long && !all ? startOfText(text, most) : text} bare /></div>
      {long && <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : whole}</Button>}
    </div>
  );
}

export function Cards({ items, size, acts, first = FIRST }: { items: PlacedAsset[]; size: PictureSize; acts: CardActs; first?: number }) {
  const [all, setAll] = useState(false);
  const shown = all ? items : items.slice(0, first);
  return (
    <>
      <ul className={cn("grid grid-cols-1 gap-3", gridOf(size))}>{shown.map((i) => <AssetCard key={i.id} item={i} size={size} acts={acts} />)}</ul>
      {shown.length < items.length && <div><Button type="button" variant="outline" onClick={() => setAll(true)}>Show {sayCount(items.length - shown.length)} more</Button></div>}
    </>
  );
}

interface SectionProps {
  collection: string;
  section: PageSection;
  at: number;
  /** It is the only one, so it needs no "Section 1". */
  alone: boolean;
  /** Its assets, where the first read of the collection brought them all. */
  items?: PlacedAsset[];
  size: PictureSize;
  acts: (inSection: PlacedAsset[]) => CardActs;
}

export const headingId = (at: number) => `section-${at + 1}`;

/** A section of a collection. A long collection reads each when it comes near. */
export function Section({ collection, section, at, alone, items, size, acts }: SectionProps) {
  const [box, seen] = useSeen<HTMLElement>();
  const title = titleOf(section, at);
  return (
    <section ref={box} aria-labelledby={headingId(at)} className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
      <h2 id={headingId(at)} tabIndex={-1} className={cn("scroll-mt-4 text-base font-semibold wrap-anywhere outline-none", !section.title && (alone ? "sr-only" : "font-normal text-muted-foreground"))}>
        {title} {section.title && <span className="font-normal text-muted-foreground">{sayCount(section.assets)}</span>}
      </h2>
      {section.description && <Written text={section.description} most={360} whole="Show all" />}
      {section.assets === 0
        ? <p className="text-muted-foreground">No assets in this section yet.</p>
        : items ? <Cards items={items} size={size} acts={acts(items)} /> : <LaterCards {...{ collection, section, size, acts, seen }} />}
    </section>
  );
}

function LaterCards({ collection, section, size, acts, seen }: Pick<SectionProps, "collection" | "section" | "size" | "acts"> & { seen: boolean }) {
  const read = usePlacedAssets(collection, { section: section.id }, seen);
  if (read.isError && !read.data) return <NotLoaded small what="The assets of this section" onRetry={() => void read.refetch()} />;
  const items = read.data?.pages.flatMap((p) => p.items);
  if (!items) return <Waiting n={Math.min(section.assets, FIRST)} size={size} />;
  return <Cards items={items} size={size} acts={acts(items)} />;
}

/** As many empty cards as there will be, so that nothing moves when they load. */
export function Waiting({ n, size }: { n: number; size: PictureSize }) {
  return <div role="status" aria-label="Loading the assets" className={cn("grid grid-cols-1 gap-3", gridOf(size))}>{Array.from({ length: n }, (_, i) => <Skeleton key={i} className={size === "none" ? "h-16" : "h-44"} />)}</div>;
}
