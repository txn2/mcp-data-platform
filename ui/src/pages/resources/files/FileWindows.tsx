import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { useSharePersonas } from "@/api/portal/hooks";
import { MOST, trashFile } from "@/api/portal/hooks/fileActions";
import { againFiles, takeBackFiles, type FileRow } from "@/api/portal/hooks/resourceList";
import { useItemUses } from "@/api/portal/hooks/whoCanOpen";
import { useAddFolderGrant, useFolderGrants, useRemoveFolderGrant, type FolderGrant } from "@/api/resources/folderGrants";
import { toastWithUndo } from "@/api/changes";
import type { DownloadExpiry } from "@/api/resources/links";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { OnceSheet } from "@/components/patterns/OnceSheet";
import { sayLoss } from "@/components/reading/loss";
import { recipientFrom, useRecipientSource } from "@/components/share/recipients";
import { CheckField, RadioField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import type { PickItem } from "@/lib/picker";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { useSending } from "@/lib/useSending";
import { plural } from "@/lib/values";
import { useApplyFiles } from "./changing";
import { downloadLink, isOneFile, type ZipFrom } from "./downloads";
import { FormSheet, type FormProps } from "./FileForms";
import { nounOf, reached, sayItems, type FolderItem, type Kept } from "./items";

/** Said in place of a form when a change would reach more files than go at once. */
export function TooMany({ items, does, onClose }: { items: Kept[]; /** "move" */ does: string; onClose: () => void }) {
  const one = items.length === 1;
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      blocked
      title={one ? `${nameInTitle(items[0]!.name, "folder")} is too large to ${does} at once` : `These are too many to ${does} at once`}
      description={`${one ? "It holds" : "You chose"} ${plural(reached(items), "file")}. At most ${MOST} can go at once. ${one ? `Open it, and ${does} the files in parts.` : "Choose fewer."}`}
    />
  );
}

/** Makes a link that downloads files without signing in, and copies it. */
export function DownloadLinkSheet({ items, from, onClose }: { items: Kept[]; from: ZipFrom; onClose: () => void }) {
  const [how, setHow] = useState<DownloadExpiry>("single_download");
  const [shown, setShown] = useState<string | null>(null);
  const state = useSending("The link was not made");
  const works = how === "6h" ? "The link works for 6 hours, without signing in." : "The link works for one download, without signing in.";
  const made = ({ url, leftOut }: { url: string; leftOut: number }) => {
    const out = leftOut ? ` ${plural(leftOut, "file")} that you cannot download ${leftOut === 1 ? "is" : "are"} not in it.` : "";
    if (!navigator.clipboard) return setShown(url);
    navigator.clipboard.writeText(url).then(() => { toast({ text: `Link copied. ${works}${out}` }); onClose(); }, () => setShown(url));
  };
  if (shown) return <OnceSheet title="The download link is ready" about={sayItems(items)} what="the link" values={[{ label: "The link", value: shown }]} warning="The portal will not show the link again." onClose={onClose}><p>{works}</p></OnceSheet>;
  return (
    <FormSheet title="Download link" about={`For ${sayItems(items)}${isOneFile(items) ? "" : ", as one ZIP file"}`} act="Make and copy" doing="Making it…" state={state} dirty={false} onClose={onClose} onSubmit={() => state.run(() => downloadLink(items, from, how), { onDone: made })}>
      <p>Anyone with this link can download the files without signing in. Send it only to people who should have the files.</p>
      <RadioField label="It works" value={how} onChange={setHow} options={[{ value: "single_download", label: "For one download" }, { value: "6h", label: "For 6 hours", help: "No limit on downloads." }]} />
    </FormSheet>
  );
}

const ANYWAY = "Tick this to move the file to Trash.";
const EMPTY_SPACE = "Move it anyway. Visitors to the site will see an empty space.";

/** Asks before one file goes to Trash, with what will miss it. A site that shows it needs a yes of its own. */
export function TrashOneFile({ file, onClose, onDone }: { file: Pick<FileRow, "id" | "name"> & { on_site?: boolean }; onClose: () => void; onDone: () => void }) {
  const qc = useQueryClient();
  const uses = useItemUses("resources", file.id);
  const [served, setServed] = useState(Boolean(file.on_site));
  const [anyway, setAnyway] = useState(false);
  const [asked, setAsked] = useState(false);
  const state = useSending("The file was not moved");
  const send = () => state.run(() => trashFile(file.id, anyway), {
    onFailed: (e) => {
      if ((e as { status?: number }).status !== 409 || served) return null;
      setServed(true);
      return "A site shows this file. Say that it can go, and try again.";
    },
    onDone: () => {
      againFiles(qc);
      toastWithUndo(`“${file.name}” moved to Trash`, takeBackFiles({ action: "trash", requested: 1, applied: [file.id], skipped: [] }, { action: "trash" }), () => againFiles(qc));
      onDone();
    },
  });
  const loss = uses.data && sayLoss(uses.data.used_by, "file");
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      destructive
      title={`Move ${nameInTitle(file.name, "file")} to Trash?`}
      name={file.name}
      description={
        <div className="grid gap-2">
          {loss && <p>{loss}</p>}
          <p>Links to it stop working, and people it is shared with lose access. You can restore the file, with all its versions, from Trash for 30 days.</p>
          {served && <CheckField label={EMPTY_SPACE} error={asked && !anyway ? ANYWAY : undefined} value={anyway} onChange={setAnyway} />}
        </div>
      }
      confirmLabel="Move to Trash"
      cancelLabel="Keep it"
      loading={state.busy}
      error={state.failure || undefined}
      onConfirm={() => { if (!served || anyway) send(); else setAsked(true); }}
    />
  );
}

/** What goes with these, and what stays. */
function Gone({ items }: { items: Kept[] }) {
  const files = reached(items);
  const folders = items.filter((i) => i.kind === "folder").length;
  const sites = items.filter((i) => i.kind === "file" && i.row.on_site).length;
  const [whole, are] = folders === 1 ? ["The folder", "is"] : ["The folders", "are"];
  return (
    <div className="grid gap-2">
      {folders > 0 && <p>{files ? `${whole} and ${plural(files, "file")} in all are deleted.` : `${whole} ${are} empty.`}</p>}
      {sites > 0 && <p>{plural(sites, "file is", "files are")} on a site. A file that a site shows stays: delete it alone to decide about the site.</p>}
      {files > 0 && <p>You can restore the {files === 1 ? "file, with all its versions," : "files, with all their versions,"} from Trash for 30 days.</p>}
    </div>
  );
}

const askTrash = (items: Kept[]) => {
  const [first, ...rest] = items;
  if (rest.length) return { title: `Move ${plural(items.length, ...nounOf(items))} to Trash?`, affected: { label: "These go", items: items.map((i) => i.name) }, cancelLabel: "Keep them" };
  return { title: `Delete ${nameInTitle(first!.name, first!.kind)}?`, name: first!.name, cancelLabel: "Keep it" };
};

/** Asks before files and folders go to Trash. */
export function TrashItems({ items, mine, scope, onClose, onDone }: FormProps) {
  const state = useApplyFiles(items, { mine, scope, onDone });
  const [button, said] = reached(items) ? ["Move to Trash", "moved to Trash"] : ["Delete", "deleted"];
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      destructive
      {...askTrash(items)}
      description={<Gone items={items} />}
      confirmLabel={button}
      loading={state.busy}
      error={state.failure || undefined}
      onConfirm={() => state.run({ does: "trash" }, { done: (what) => `${what} ${said}`, did: "moved" })}
    />
  );
}

const PERSONA = "persona:";
const idOf = (g: FolderGrant) => (g.persona ? PERSONA + g.persona : g.email!);

/** Who may change what is in a folder of Global, besides administrators. */
export function WhoMayChangeSheet({ item: { row }, onClose }: { item: FolderItem; onClose: () => void }) {
  const list = useFolderGrants(row.path, true);
  if (!list.data) {
    return (
      <FormSheet title={`Who can change “${row.name}”`} act="Save" doing="Saving…" state={{ busy: false, failure: "" }} reason="It is still loading." dirty={false} onClose={onClose} onSubmit={() => {}}>
        {list.isError ? <NotLoaded what="Who can change this folder" onRetry={() => void list.refetch()} /> : <LoadingRows rows={2} />}
      </FormSheet>
    );
  }
  return <Grants folder={row.path} name={row.name} grants={list.data.grants} onClose={onClose} />;
}

function Grants({ folder, name, grants, onClose }: { folder: string; name: string; grants: FolderGrant[]; onClose: () => void }) {
  const personas = useSharePersonas().data?.personas ?? [];
  const source = useRecipientSource(personas, { placeholder: "Search people and personas", guestDetail: "Not known here yet", footer: "" });
  const [own, above] = [grants.filter((g) => !g.inherited), grants.filter((g) => g.inherited)];
  const named = (g: FolderGrant): PickItem => ({ id: idOf(g), name: g.persona ? (personas.find((p) => p.name === g.persona)?.display_name ?? g.persona) : g.email!, email: g.email });
  const [chosen, setChosen] = useState<PickItem[]>(() => own.map(named));
  const add = useAddFolderGrant();
  const remove = useRemoveFolderGrant();
  const state = useSending("It was not saved");
  const [gone, fresh] = [own.filter((g) => !chosen.some((i) => i.id === idOf(g))), chosen.filter((i) => !own.some((g) => idOf(g) === i.id))];
  const save = async () => {
    await Promise.all([
      ...gone.map((g) => remove.mutateAsync(g.id)),
      ...fresh.map((i) => { const r = recipientFrom(i, personas); return add.mutateAsync({ folder, ...(r.persona ? { persona: r.persona } : { email: r.email }) }); }),
    ]);
  };
  const said = chosen.length ? `${plural(chosen.length, "person or persona", "people and personas")} can change what is in “${name}”` : "Only administrators can change it now";
  return (
    <FormSheet title={`Who can change “${name}”`} act="Save" doing="Saving…" state={state} dirty={gone.length + fresh.length > 0} onClose={onClose} onSubmit={() => state.run(save, { onDone: () => { toast({ text: said }); onClose(); } })}>
      <PickManyField label="People and personas, besides administrators" help="They can add, change, move and delete files in this folder, but not the folder itself. Everyone in the company can read it. A persona that may not upload cannot add files here either." source={source} known={chosen} value={chosen.map((i) => i.id)} onChange={(_, items) => setChosen(items)} />
      {above.length > 0 && <p className="text-muted-foreground">Through a folder above it also: {above.map((g) => named(g).name).join(", ")}.</p>}
    </FormSheet>
  );
}
