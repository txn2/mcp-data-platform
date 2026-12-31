import { useState } from "react";
import { TriangleAlert } from "lucide-react";

import { makeFolder, tooLargeOf, useFolderPlan } from "@/api/portal/hooks/fileActions";
import type { FolderMovePlan } from "@/api/resources/types";
import { CheckField } from "@/components/ui/choice-field";
import { Loading, LoadingRows, Note } from "@/components/ui/say";
import { listed } from "@/lib/peopleWords";
import { plural } from "@/lib/values";
import { folderMove, useApplyFiles } from "./changing";
import { FormSheet, type FormProps } from "./FileForms";
import { sayItems, type FolderItem, type Kept } from "./items";
import { isPerson, libraryName, NO_DEEPER } from "./libraries";
import { goesTo, PlaceFields, type Chosen } from "./PlaceFields";
import { DEEPEST, depthOf, isUnder, joinPath, nameOf, parentOf, type FilePlace } from "./place";
import { TooLarge } from "./TooLarge";

const upOf = (item: Kept) => (item.kind === "folder" ? parentOf(item.row.path) : (item.row.path ?? ""));

/** Why these cannot go to a folder. */
function whyNotThere(items: Kept[], { library, path }: FilePlace): string | undefined {
  if (items.every((i) => i.row.library === library && upOf(i) === path)) return "Current location";
  const folders = items.filter((i): i is FolderItem => i.kind === "folder");
  if (folders.some((f) => f.row.library === library && isUnder(path, f.row.path))) return "A folder cannot be moved into itself";
  return folders.length && depthOf(path) >= DEEPEST ? NO_DEEPER : undefined;
}

export const siteNames = ({ names, others = 0 }: FolderMovePlan["sites"]) =>
  listed([...names.map((n) => `“${n}”`), ...(others ? [`${plural(others, "site")} you do not have access to`] : [])]);

function Conflicts({ plan }: { plan: FolderMovePlan }) {
  const [first] = plan.conflicts;
  return (
    <Note tone="error" title={`${plural(plan.conflict_count, "file has", "files have")} a name that already exists in this folder.`}>
      {first?.name ? `“${first.name}” already exists.  ` : ""}Choose another folder, or rename the {plan.conflict_count === 1 ? "file" : "files"} first. Nothing was moved.
    </Note>
  );
}

/** What moving one folder does: who can open it then, and which sites stop showing it. */
function Plan({ plan, agreed, onAgree }: { plan: FolderMovePlan; agreed: boolean; onAgree: (yes: boolean) => void }) {
  if (plan.conflict_count > 0) return <Conflicts plan={plan} />;
  const reads = plan.readers_after === plan.readers_now ? "" : ` ${plan.readers_after} will have access there. Currently: ${plan.readers_now}.`;
  return (
    <>
      <p>{plural(plan.files, "file", "files")} will be moved.{reads}</p>
      {plan.confirm && <CheckField label={`Move anyway. ${siteNames(plan.sites)} will stop showing these files.`} needed="Select this option to move the folder." value={agreed} onChange={onAgree} />}
    </>
  );
}

/** Whether a folder's move is still being looked at, or cannot be made. */
const whyWait = (one: boolean, plan: { isFetching: boolean; error: Error | null; data?: FolderMovePlan }) => {
  if (!one) return undefined;
  if (plan.isFetching) return "Still checking.";
  if (tooLargeOf(plan.error)) return "This folder is too large to move at once.";
  if (plan.data && plan.data.conflict_count > 0) return "A file name already exists there.";
  return undefined;
};

function Checked({ plan, agreed, onAgree }: { plan: { isFetching: boolean; error: Error | null; data?: FolderMovePlan }; agreed: boolean; onAgree: (yes: boolean) => void }) {
  if (plan.isFetching) return <Loading label="Checking the move"><LoadingRows rows={1} /></Loading>;
  const large = tooLargeOf(plan.error);
  if (large) return <TooLarge of={large} />;
  if (plan.error) return <Note tone="error" title="The items cannot be moved there">{plan.error.message}</Note>;
  return plan.data ? <Plan plan={plan.data} agreed={agreed} onAgree={onAgree} /> : null;
}

interface Props extends FormProps {
  /** Where they stand now, to start from. */
  from: FilePlace;
  /** Only within this library, such as a project's. */
  only?: string;
  /** They were dropped on a folder: it is chosen already. */
  onto?: FilePlace;
}

const startAt = ({ from, only, onto }: Pick<Props, "from" | "only" | "onto">): Chosen => onto ?? { library: only ?? (/^(mine|global|persona|project)/.test(from.library) ? from.library : "mine"), path: null };

/** Makes the new folder first, if one was named, and then moves. */
function useMove({ items, mine, scope, onDone }: Pick<Props, "items" | "mine" | "scope" | "onDone">, to: Chosen) {
  const state = useApplyFiles(items, { mine, scope, onDone });
  const [refused, setRefused] = useState("");
  const [making, setMaking] = useState(false);
  const make = async ({ path }: FilePlace) => {
    setRefused("");
    if (!to.made || isPerson(to.library)) return true;
    setMaking(true);
    try {
      await makeFolder(scope(to.library), path);
      return true;
    } catch (e) {
      setRefused(`Nothing was moved, because the folder “${to.made}” could not be created: ${(e as Error).message}.`);
      return false;
    } finally {
      setMaking(false);
    }
  };
  const move = async (place: FilePlace, confirm?: string) => {
    if (!(await make(place))) return;
    const there = nameOf(place.path) || libraryName(place.library);
    state.run({ does: "move", to: { ...place, confirm } }, { done: (what) => `${what} moved to “${there}”`, did: "moved" });
  };
  return { move, busy: state.busy || making, failure: refused || state.failure };
}

const onSite = (items: Kept[]) => items.some((i) => i.kind === "file" && i.row.on_site);

/** Moves files and folders to another folder, also in another library. */
export function MoveSheet({ items, mine, scope, from, only, onto, onClose, onDone }: Props) {
  const [to, setTo] = useState<Chosen>(() => startAt({ from, only, onto }));
  const [agreed, setAgreed] = useState(false);
  const state = useMove({ items, mine, scope, onDone }, to);
  const place = goesTo(to);
  const [first, ...rest] = items;
  const folder = rest.length === 0 && first!.kind === "folder" ? first : null;
  const asks = folder && place ? folderMove(folder.row, { library: place.library, path: joinPath(place.path, folder.name) }, mine) : null;
  const plan = useFolderPlan(asks);
  const allFiles = items.every((i) => i.kind === "file");
  const change = (next: Chosen) => {
    setAgreed(false);
    setTo(next);
  };
  const send = () => { if (place) void state.move(place, agreed ? plan.data?.confirm : undefined); };
  return (
    <FormSheet title={`Move ${sayItems(items)}`} act="Move here" doing="Moving…" state={state} reason={whyWait(asks !== null, plan)} dirty={to.path !== null && !onto} onClose={onClose} onSubmit={send}>
      <PlaceFields value={to} onChange={change} library={only} people={allFiles} refuse={(at) => whyNotThere(items, at)} />
      {asks && <Checked plan={plan} agreed={agreed} onAgree={setAgreed} />}
      {!folder && onSite(items) && <p className="flex gap-1.5 text-muted-foreground"><TriangleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />A site uses some of these files. They will no longer be shown on the site after the move.</p>}
    </FormSheet>
  );
}
