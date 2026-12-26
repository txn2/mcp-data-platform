import { useState } from "react";
import { Trash2 } from "lucide-react";

import { useSiteDone } from "@/api/sites/base";
import { pictureAddress, useCaptures, useDeleteCapture, type Capture } from "@/api/sites/captures";
import { AuthImg } from "@/components/AuthImg";
import { Button, IconButton } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { sayCount, sayWhen } from "@/lib/values";
import { wordsOf } from "../words";
import { sizeWord } from "./captureForm";

const FEW = 3;

function screens({ asked, pictures }: Capture): string {
  const others = asked.sizes && asked.sizes.length > 1 ? " and two other screens" : "";
  return `${sizeWord(pictures[0]?.size ?? "desktop")}${others}${asked.color_scheme === "dark" ? ", dark" : ""}`;
}

/** The pictures the person took in the last days. Nobody else sees them. */
export function EarlierPictures({ site, now, onOpen }: { site: string; /** The one that is shown. */ now: string; onOpen: (id: string) => void }) {
  const read = useCaptures(site);
  const { remove, restore, refresh } = useDeleteCapture(site);
  const done = useSiteDone(site);
  const [all, setAll] = useState(false);
  const items = (read.data?.items ?? []).filter((c) => c.id !== now);
  const drop = (c: Capture) => remove.mutate(c.id, { onSuccess: () => done(`Screenshot of ${c.path.slice(0, 60)} deleted`, () => restore(c.id).then(refresh)) });
  return (
    <section className="grid gap-1">
      <h3 className="font-semibold">Your other screenshots</h3>
      <Unread read={read} none={items.length === 0} />
      <ul>
        {(all ? items : items.slice(0, FEW)).map((c) => (
          <li key={c.id} className="flex items-center gap-2 border-b py-1.5 last:border-b-0">
            <AuthImg src={pictureAddress(site, c.id, 1)} alt="" className="h-10 w-13 shrink-0 rounded-sm border bg-muted object-cover object-top" />
            <Button type="button" variant="link" wrap className="min-w-0 flex-1 justify-start px-0 text-left" onClick={() => onOpen(c.id)}><span className="min-w-0 wrap-anywhere">{c.path}<span className="block font-normal text-muted-foreground">{screens(c)}. {c.environment}, release {sayCount(c.release)}, {sayWhen(new Date(c.created_at))}</span></span></Button>
            <IconButton type="button" variant="ghost" label={`Delete screenshot of ${c.path.slice(0, 80)}`} onClick={() => drop(c)}><Trash2 aria-hidden /></IconButton>
          </li>
        ))}
      </ul>
      {remove.isError && <p role="alert">The screenshot could not be deleted: {wordsOf(remove.error)}</p>}
      {items.length > FEW && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${items.length}`}</Button>}
      <p className="text-muted-foreground">This list is visible only to you. Screenshots are deleted after {read.data?.days ?? 7} days. Save them to Resources to keep them longer.</p>
    </section>
  );
}

function Unread({ read, none }: { read: ReturnType<typeof useCaptures>; none: boolean }) {
  if (read.isError) return <NotLoaded small what="Your other screenshots" onRetry={() => void read.refetch()} />;
  if (read.isLoading) return <Loading label="Loading your other screenshots"><LoadingRows rows={2} /></Loading>;
  return none && <p className="text-muted-foreground">No other screenshots.</p>;
}
