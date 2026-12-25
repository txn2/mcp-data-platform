import { useState } from "react";

import { changedSince } from "@/api/changes";
import { useSiteDone } from "@/api/sites/base";
import { useFileUses } from "@/api/sites/files";
import { useChangeFolders, useSiteFolders, type SiteFolder, type SiteFolders } from "@/api/sites/folders";
import type { FolderPlace, Site } from "@/api/sites/site";
import { RadioField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { TextField } from "@/components/ui/text-field";
import { listed } from "@/lib/peopleWords";
import { plural } from "@/lib/values";
import { AskSheet } from "@/pages/projects/frame/AskSheet";
import { FolderField } from "../FolderField";
import { FormSheet } from "../FormSheet";
import { openAddress, PersonName } from "../frame/SiteHead";
import { bareAddress, quoted, wordsOf } from "../words";
import { cleanPrefix, prefixProblem } from "./prefix";

type Place = Omit<FolderPlace, "content">;

/** Changes the list a person saw, and says so when somebody else changed it first. */
function useEdit(site: Site, list: SiteFolders) {
  const change = useChangeFolders(site.name);
  const { refetch } = useSiteFolders(site.name);
  const [by, setBy] = useState<string | null>(null);
  return {
    change,
    version: list.version,
    onError: (e: unknown) => {
      const other = changedSince(e);
      setBy(other ? (other.by ?? "Somebody") : null);
      if (other) void refetch();
    },
    note: by !== null && <Note tone="warn" title={<><PersonName email={by} /> changed the folders of this site a moment ago.</>}>The list is read again. Look at it, then press the button again.</Note>,
  };
}

const PAGES = "pages";
const kindOf = (f: SiteFolder) => (f.content ? PAGES : "files");
const placeOf = (f: SiteFolder): Place | null => (f.state === "gone" ? null : f);

/** Connects a folder, or puts another one in its place. */
export function FolderSheet({ folder, ...rest }: { site: Site; list: SiteFolders; folder?: SiteFolder; onClose: () => void }) {
  return folder ? <ChangeFolder {...rest} folder={folder} /> : <AddFolder {...rest} />;
}

function AddFolder({ site, list, onClose }: { site: Site; list: SiteFolders; onClose: () => void }) {
  const [place, setPlace] = useState<Place | null>(null);
  const [typed, setTyped] = useState("");
  const [as, setAs] = useState("files");
  const { change, version, onError, note } = useEdit(site, list);
  const done = useSiteDone(site.name);
  const prefix = cleanPrefix(typed);
  const problem = (text: string) => prefixProblem(text, list.items.map((f) => f.prefix));
  const good = typed.trim() !== "" && !problem(typed);
  const open = site.environments.filter((e) => e.public_domains.length > 0).map((e) => e.name);
  const send = () => {
    if (!place || !good) return;
    const { scope, scope_id, folder } = place;
    change.mutate({ what: "add", version, folder: { prefix, scope, scope_id, folder, content: as === PAGES } }, { onError, onSuccess: ({ undo }) => { onClose(); done(`${folder} is connected at ${prefix}`, undo); } });
  };
  return (
    <FormSheet title="Add a folder" about={quoted(site.name)} act="Add folder" acting="Adding…" fault="The folder was not added" dirty={Boolean(place || typed)} busy={change.isPending} error={change.error} note={note} onSubmit={send} onClose={onClose}>
      <FolderField value={place} onChange={setPlace} />
      <TextField label="Address on the site" required missing="Type an address, such as /photos/." example="/photos/" help="Starts with /, for example /photos/." value={typed} onChange={setTyped} check={problem} />
      {good && <p className="-mt-2 text-muted-foreground wrap-anywhere">A file opens at {bareAddress(openAddress(site))}{prefix}{as === PAGES ? "winter-sale" : "harbor-street.jpg"}</p>}
      <KindField value={as} onChange={setAs} />
      {open.length > 0 && <p className="text-muted-foreground">{listed(open)} {open.length === 1 ? "is" : "are"} public, so anyone can open these files.</p>}
    </FormSheet>
  );
}

function ChangeFolder({ site, list, folder: now, onClose }: { site: Site; list: SiteFolders; folder: SiteFolder; onClose: () => void }) {
  const [place, setPlace] = useState(placeOf(now));
  const [as, setAs] = useState<string>(kindOf(now));
  const { change, version, onError, note } = useEdit(site, list);
  const done = useSiteDone(site.name);
  const { prefix } = now;
  const send = () => {
    if (!place) return;
    const { scope, scope_id, folder } = place;
    change.mutate({ what: "change", version, folder: { prefix, scope, scope_id, folder, content: as === PAGES } }, { onError, onSuccess: ({ undo }) => { onClose(); done(`${prefix} is changed`, undo); } });
  };
  return (
    <FormSheet title={`Change ${prefix}`} about={quoted(site.name)} act="Save" acting="Saving…" fault="The folder was not changed" dirty={place !== placeOf(now) || as !== kindOf(now)} busy={change.isPending} error={change.error} note={note} onSubmit={send} onClose={onClose}>
      <FolderField value={place} onChange={setPlace} />
      <p className="text-muted-foreground">The address {prefix} cannot be changed. To use another address, add the folder again and remove this one.</p>
      <KindField value={as} onChange={setAs} />
    </FormSheet>
  );
}

function KindField({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  return (
    <>
      <RadioField label="Show the files as" value={value} onChange={onChange} options={[{ value: "files", label: "Files", help: "Pictures, documents and downloads are shown unchanged." }, { value: PAGES, label: "Pages", help: "Each file becomes a page. The templates of the site give the pages their look." }]} />
      {value === PAGES && <Note tone="warn" title="Everyone who can change files in this folder can then change pages of the site." />}
    </>
  );
}

/** What visitors lose when a folder is taken off the site. */
function Lost({ site, list, folder: f }: { site: Site; list: SiteFolders; folder: SiteFolder }) {
  if (f.state === "gone") return <p>The addresses already show “Not found”.</p>;
  return f.content ? <LostPages list={list} /> : <LostFiles site={site.name} folder={f} />;
}

function LostPages({ list }: { list: SiteFolders }) {
  // The pages are counted for all folders together.
  const pages = list.items.filter((x) => x.content).length === 1 ? (list.pages[list.pages.length - 1]?.pages ?? 0) : 0;
  return <p>{pages > 0 ? `${plural(pages, "page")} of the site ${pages === 1 ? "is" : "are"} no longer available.` : "The pages made from it are no longer available."} Visitors see “Not found” at these addresses.</p>;
}

function LostFiles({ site, folder: f }: { site: string; folder: SiteFolder }) {
  const uses = useFileUses(site, f.prefix.slice(1), true);
  const total = uses.data?.total;
  if (total === undefined) return <p role="status">{uses.isError ? "Pages that use files from this folder lose their pictures and links." : "Looking for pages that use its files…"}</p>;
  return <p>{total === 0 ? "No page uses files from this folder." : `${plural(total, "page uses", "pages use")} files from this folder. Their pictures and links stop working.`}</p>;
}

export function RemoveFolder({ site, list, folder: f, onClose }: { site: Site; list: SiteFolders; folder: SiteFolder; onClose: () => void }) {
  const { change, version, onError, note } = useEdit(site, list);
  const done = useSiteDone(site.name);
  const remove = () => change.mutate({ what: "remove", version, folder: { prefix: f.prefix } }, { onError, onSuccess: ({ undo }) => { onClose(); done(`${f.prefix} is removed from the site`, undo); } });
  return (
    <AskSheet title={`Remove ${f.prefix} from the site?`} act="Remove from site" no="Keep it" danger busy={change.isPending && "Removing…"} failure={change.error && !note && `The folder was not removed. ${wordsOf(change.error)}`} onClose={onClose} onAct={remove}>
      {note}
      <Lost site={site} list={list} folder={f} />
      <p>{f.state !== "gone" && "The folder and its files stay in Resources. "}This changes all environments at once.</p>
    </AskSheet>
  );
}
