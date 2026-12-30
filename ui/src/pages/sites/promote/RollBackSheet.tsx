import { useState } from "react";

import { useSiteDone } from "@/api/sites/base";
import { useEarlier, useRollBack, type EarlierRelease } from "@/api/sites/environments";
import { environmentOf, pictureOf, statusOf, type SiteEnvironment } from "@/api/sites/site";
import { releasePicture } from "@/api/sites/releases";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { PersonName } from "../frame/SiteHead";
import type { DialogProps } from "../frame/dialogs";
import { FormSheet } from "../FormSheet";
import { BeforeAfter } from "./PromoteSheet";

const FIRST = 5;
const MORE = 20;
/** The most the server gives in one answer. */
const MOST = 50;

/** Puts an earlier release online again (#3384). It never needs an approval. */
export function RollBackSheet({ asked, ...props }: DialogProps) {
  const e = environmentOf(props.site, asked.environment ?? "");
  return e ? <RollBack {...props} environment={e} asked={asked.release} /> : null;
}

const actOf = (to?: number) => (to ? `Roll back to release ${sayCount(to)}` : "Roll back");

/** One that was asked for by its number may be older than those that are listed. */
const apartOf = (items: EarlierRelease[], asked?: number) => (asked !== undefined && !items.some((r) => r.number === asked) ? [{ value: String(asked), label: `Release ${sayCount(asked)}` }] : []);

function Unread({ failed, onRetry }: { failed: boolean; onRetry: () => void }) {
  return failed ? <NotLoaded small what="The earlier releases" onRetry={onRetry} /> : <Loading label="Loading the earlier releases"><LoadingRows rows={3} /></Loading>;
}

/** The one to go back to when nobody chose: the server's advice, or the newest. */
const adviceOf = (items: EarlierRelease[]) => (items.find((r) => r.default) ?? items[0])?.number;

function RollBack({ site, environment: e, asked, onClose }: Pick<DialogProps, "site" | "onClose"> & { environment: SiteEnvironment; asked?: number }) {
  const [limit, setLimit] = useState(FIRST);
  const [picked, setPicked] = useState(asked);
  const earlier = useEarlier(site.name, e.name, limit);
  const roll = useRollBack(site.name);
  const done = useSiteDone(site.name);
  const items = earlier.data?.items ?? [];
  const to = picked ?? adviceOf(items);
  const send = () => to && roll.mutate({ environment: e.name, release: to }, { onSuccess: (a) => { onClose(); done(`${e.name} rolled back to release ${sayCount(to)}`, a.undo); } });
  const options = [...apartOf(items, asked), ...items.map((r) => ({ value: String(r.number), label: `Release ${sayCount(r.number)}`, help: <About release={r} environment={e.name} /> }))];
  return (
    <FormSheet title={`Roll back ${e.name}`} about={`${e.name} currently has release ${sayCount(e.release)}`} act={actOf(to)} acting="Rolling back…" fault="The release could not be rolled back" dirty={false} busy={roll.isPending} error={roll.error} onSubmit={send} onClose={onClose}>
      <p>{said(e)} No files are deleted. You can promote release {sayCount(e.release)} again later.</p>
      {to && <BeforeAfter now={{ src: pictureOf(site.name, e.name, e.release, e.tile_drawn_at), words: `Current: release ${sayCount(e.release)}` }} next={{ src: releasePicture(site.name, to, e.name), words: `New: release ${sayCount(to)}` }} />}
      {!earlier.data && <Unread failed={earlier.isError} onRetry={() => void earlier.refetch()} />}
      {options.length > 0 && <RadioField label="Release" value={String(to)} onChange={(v) => setPicked(Number(v))} options={options} />}
      {earlier.data && options.length === 0 && <p>There is no earlier release in {e.name} to go back to.</p>}
      {earlier.data && <More {...earlier.data} shown={items.length} environment={e.name} busy={earlier.isPlaceholderData} onMore={() => setLimit(Math.min(MOST, limit + MORE))} />}
    </FormSheet>
  );
}

function said(e: SiteEnvironment) {
  if (statusOf(e) === "offline") return `${e.name} is offline and stays offline until you bring it online.`;
  return statusOf(e) === "redirect" ? `${e.name} redirects visitors, so they do not see the release yet.` : "Visitors will see the earlier release immediately.";
}

function About({ release: r, environment }: { release: EarlierRelease; environment: string }) {
  return (
    <span className="grid gap-0.5">
      <span className="line-clamp-2 text-foreground">{r.note.trim() || "No note"}</span>
      <span>{r.files_back !== undefined && <>{plural(r.files_back, "file")} {r.files_back === 1 ? "changes" : "change"} back. </>}In {environment} since {sayWhen(new Date(r.served_at), new Date())}, created by <PersonName email={r.created_by} /></span>
    </span>
  );
}

function More({ total, shown, deleted, keeps, environment, busy, onMore }: { total: number; shown: number; deleted: number; keeps: number; environment: string; busy: boolean; onMore: () => void }) {
  if (shown < total && shown < MOST) return <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" busy={busy && "Loading…"} onClick={onMore}>Show {Math.min(MORE, total - shown, MOST - shown)} more</Button>;
  if (shown < total) return <p className="text-muted-foreground">The {MOST} latest are shown. Older releases are listed in Releases.</p>;
  if (deleted > 0 && keeps > 0) return <p className="text-muted-foreground">{environment} keeps its last {plural(keeps, "release")}. Older ones were deleted.</p>;
  return null;
}
