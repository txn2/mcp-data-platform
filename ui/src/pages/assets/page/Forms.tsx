import { useState, type ReactNode } from "react";
import { LayoutGrid } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";

import { changedSince, toastWithUndo } from "@/api/changes";
import { changeAssets, findAssets, type AssetBulk } from "@/api/portal/hooks/assetList";
import { againAsset, useKeepPreview, useKeepVersions, useReadersSee, useSaveAbout, useSaveCopy } from "@/api/portal/hooks/assetPage";
import { endOfDayUTC, useUnverifyAsset, useVerifyAsset } from "@/api/portal/hooks/assetMarks";
import type { AssetStatus, AssetStatusValue } from "@/api/portal/types";
import { useAsset } from "@/api/portal/hooks";
import { Button } from "@/components/ui/button";
import { ListField, RadioField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { NumberField } from "@/components/ui/quantity-field";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import type { PickSource } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { TRUNCATED_TAG } from "@/lib/truncation";
import { useSending } from "@/lib/useSending";
import { plural, sayDate } from "@/lib/values";
import { useTagSource } from "../parts/tagSource";
import { KIND_WORD, quoted, statusWord } from "../parts/words";
import type { AssetDoingHere } from "./Head";
import type { AssetThing } from "./thing";

interface FormProps {
  thing: AssetThing;
  onClose: () => void;
}

/** The frame of the small forms about one asset. */
function OneForm({ title, about, act, doing, dirty, saving, ready, onSubmit, onClose, children }: {
  title: string;
  about?: string;
  act: string;
  doing: string;
  dirty: boolean;
  saving: ReturnType<typeof useSending>;
  /** Why it cannot be sent yet. */
  ready?: string;
  onSubmit: () => void;
  onClose: () => void;
  children: ReactNode;
}) {
  return (
    <Sheet
      open
      title={title}
      about={about}
      dirty={dirty}
      busy={saving.busy}
      onClose={onClose}
      onSubmit={onSubmit}
      failure={saving.failure}
      footer={<><Button type="button" variant="outline" disabled={saving.busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={saving.busy && doing} reason={ready}>{act}</Button></>}
    >
      {children}
    </Sheet>
  );
}

const MOST_TAGS = 20;

function AboutForm({ thing: { id, asset }, onClose }: FormProps) {
  const qc = useQueryClient();
  const save = useSaveAbout(id);
  // Kept by the platform itself, so it is not shown as one of the reader's.
  const own = asset.tags.filter((t) => t !== TRUNCATED_TAG);
  const kept = asset.tags.filter((t) => t === TRUNCATED_TAG);
  const [name, setName] = useState(asset.name);
  const [description, setDescription] = useState(asset.description ?? "");
  const [tags, setTags] = useState(own);
  const source = useTagSource();
  const saving = useSending("The changes were not saved");
  const [over, setOver] = useState(false);
  const before = { name: asset.name, description: asset.description ?? "", tags: asset.tags };
  const send = (from?: string) =>
    saving.run(() => save.mutateAsync({ about: { name: name.trim(), description: description.trim(), tags: [...tags, ...kept] }, from }), {
      onDone: () => {
        toastWithUndo("Changes saved", () => save.mutateAsync({ about: before }), () => againAsset(qc, id));
        onClose();
      },
      onFailed: (e) => {
        const first = changedSince(e);
        if (!first) return null;
        setOver(true);
        return `${first.by || "Somebody else"} changed this asset while you were editing. Your changes are still here. Saving again replaces theirs.`;
      },
    });
  return (
    <OneForm title="Edit name, description and tags" act={over ? "Save mine" : "Save"} doing="Saving…" saving={saving} dirty={name !== asset.name || description !== before.description || tags.join("\n") !== own.join("\n")} onClose={onClose} onSubmit={() => send(over ? undefined : asset.updated_at)}>
      <TextField required label="Name" missing="Type a name." max={255} value={name} onChange={setName} />
      <TextAreaField label="Description" help="Say what the asset shows and how to read it. People and assistants see the description in search results." rows={5} max={2000} value={description} onChange={setDescription} />
      <PickManyField label="Tags" help={`Up to ${MOST_TAGS} tags.`} max={MOST_TAGS} source={source} value={tags} onChange={setTags} known={own.map((t) => ({ id: t, name: t }))} />
    </OneForm>
  );
}

const STATUSES: { value: AssetStatusValue | "none"; label: string; help?: string }[] = [
  { value: "published", label: "Published", help: "Finished and ready to use." },
  { value: "draft", label: "Draft", help: "Not finished yet." },
  { value: "deprecated", label: "Outdated", help: "People should no longer use it. They see your note at the top." },
  { value: "none", label: "No status" },
];

const statusChange = (status: Pick<AssetStatus, "value" | "note" | "replaced_by"> | null): AssetBulk =>
  status ? { action: "set_status", status: status.value, ...(status.note && { note: status.note }), ...(status.replaced_by && { replaced_by: status.replaced_by }) } : { action: "clear_status" };

/** Any other asset the reader can open. */
const others = (id: string): PickSource => ({
  word: ["asset", "assets"],
  placeholder: "Search assets",
  search: async (text, signal) => {
    const found = await findAssets(text, signal);
    const items = found.items.filter((a) => a.id !== id).map((a) => ({ id: a.id, name: a.name, detail: `${KIND_WORD[a.kind] ?? a.kind_label}, ${a.mine ? "yours" : a.owner_email}`, icon: LayoutGrid }));
    return { items, total: found.total };
  },
});

interface StatusDraft {
  value: AssetStatusValue | "none";
  note: string;
  next: string | null;
}

const statusDraft = (s?: AssetStatus): StatusDraft => (s ? { value: s.value, note: s.note ?? "", next: s.replaced_by ?? null } : { value: "none", note: "", next: null });

function wanted({ value, note, next }: StatusDraft): AssetBulk {
  if (value === "none") return statusChange(null);
  return statusChange({ value, note: note.trim(), replaced_by: (value === "deprecated" && next) || "" });
}

function StatusForm({ thing: { id, asset }, onClose }: FormProps) {
  const qc = useQueryClient();
  const before = asset.status;
  const [was] = useState(() => statusDraft(before));
  const [draft, setDraft] = useState(was);
  const set = (part: Partial<StatusDraft>) => setDraft((d) => ({ ...d, ...part }));
  const { value, note, next } = draft;
  const instead = useAsset(was.next ?? "").data;
  const saving = useSending("The status was not changed");
  const [source] = useState(() => others(id));
  const put = async (change: AssetBulk) => {
    const { skipped } = await changeAssets([id], change);
    if (skipped[0]) throw new Error(skipped[0].reason);
  };
  const again = () => againAsset(qc, id);
  const old = value === "deprecated";
  const send = () =>
    saving.run(() => put(wanted(draft)), {
      onDone: () => {
        again();
        toastWithUndo(value === "none" ? "The status was removed" : `The status is ${statusWord(value)}`, () => put(statusChange(before ?? null)), again);
        onClose();
      },
    });
  return (
    <OneForm title="Set the status" act="Set status" doing="Setting…" saving={saving} dirty={value !== was.value || note !== was.note || next !== was.next} onClose={onClose} onSubmit={send}>
      <RadioField required label="Status" value={value} onChange={(v) => set({ value: v })} options={STATUSES} />
      {old && <PickOneField label="Asset to use instead" help="People see a link to it at the top of this asset." source={source} known={instead && [{ id: instead.id, name: instead.name, icon: LayoutGrid }]} value={next} onChange={(id) => set({ next: id })} />}
      {value !== "none" && <TextAreaField label="Note" help={old ? "Say why, or what to use now." : undefined} max={500} value={note} onChange={(v) => set({ note: v })} />}
    </OneForm>
  );
}

const DAY = 86_400_000;
const PERIODS = [
  { value: "30", label: "30 days" },
  { value: "90", label: "90 days" },
  { value: "365", label: "1 year" },
  { value: "none", label: "No end date" },
  { value: "own", label: "Until a date" },
];

const dayFrom = (days: number) => new Date(Date.now() + days * DAY).toISOString().slice(0, 10);

function VerifyForm({ thing: { id, asset }, onClose }: FormProps) {
  const verify = useVerifyAsset();
  const unverify = useUnverifyAsset();
  const [note, setNote] = useState("");
  const [period, setPeriod] = useState("90");
  const [last, setLast] = useState("");
  const saving = useSending("The asset was not verified");
  const day = period === "none" ? "" : period === "own" ? last : dayFrom(Number(period));
  const send = () =>
    saving.run(() => verify.mutateAsync({ id, note: note.trim(), expires_at: endOfDayUTC(day) }), {
      onDone: () => {
        toastWithUndo(`Version ${asset.current_version} is verified`, () => unverify.mutateAsync(id), () => {}, "The verification was removed");
        onClose();
      },
    });
  return (
    <OneForm title={asset.verification ? "Verify this asset again" : "Verify this asset"} act="Verify" doing="Verifying…" saving={saving} dirty={note !== "" || period !== "90"} onClose={onClose} onSubmit={send}>
      <p className="text-muted-foreground">You verify version {asset.current_version}, the newest one. People see your name and the date. If the asset changes later, people see “Changed since verified”.</p>
      <TextAreaField label="Checks you made" max={500} value={note} onChange={setNote} />
      <ListField required label="Valid for" help={period !== "own" && day ? `Until ${sayDate(new Date(`${day}T12:00:00`))}.` : undefined} value={period} onChange={setPeriod} options={PERIODS} />
      {period === "own" && <DateField required label="Last day" value={last} onChange={setLast} check={(v) => (v && v < dayFrom(0) ? "This day is over. Choose today or a later day." : "")} />}
    </OneForm>
  );
}

function ReadersForm({ thing: { id, asset, versions = [] }, onClose }: FormProps) {
  const see = useReadersSee(id);
  const start = asset.published_version ? asset.published_version : null;
  const [mode, setMode] = useState<"newest" | "one">(start ? "one" : "newest");
  const [version, setVersion] = useState(String(start ?? asset.current_version));
  const saving = useSending("Nothing was changed");
  const chosen = mode === "one" ? Number(version) : null;
  const send = () =>
    saving.run(() => see.mutateAsync(chosen), {
      onDone: () => {
        toastWithUndo(chosen ? `Readers see version ${chosen}` : "Readers see the newest version", () => see.mutateAsync(start), () => {});
        onClose();
      },
    });
  const offered = versions.map((v) => ({ value: String(v.version), label: `Version ${v.version}${v.version === asset.current_version ? ", the newest" : ""}`, help: v.change_summary }));
  return (
    <OneForm title="Version readers see" about={asset.name} act="Save" doing="Saving…" saving={saving} dirty={chosen !== start} onClose={onClose} onSubmit={send}>
      <RadioField
        required
        label="Which version"
        value={mode}
        onChange={setMode}
        options={[{ value: "newest", label: "Always the newest version", help: "A new version appears for readers as soon as it is saved." }, { value: "one", label: "One version that you choose", help: "New versions stay hidden from readers until you change this." }]}
      />
      {mode === "one" && <ListField required label="Version" value={version} onChange={setVersion} options={offered.length ? offered : [{ value: version, label: `Version ${version}` }]} />}
    </OneForm>
  );
}

const MOST_KEPT = 10_000;

type Keeping = "usual" | "own" | "all";

const keepingOf = (most: number | null): Keeping => (most === null ? "usual" : most === 0 ? "all" : "own");

/** How many old versions the next save deletes, and what the usual number is. */
function useLost(id: string, mode: Keeping, chosen: number | null) {
  const usual = useKeepPreview(id, null).data;
  const own = useKeepPreview(id, chosen, mode === "own" && chosen !== null).data;
  const said = { usual, own, all: undefined }[mode];
  return { usual: usual?.keep ? `The newest ${plural(usual.keep, "version")}` : "As many as usual", lost: said?.deletes ?? 0 };
}

function KeepForm({ thing: { id, asset }, onClose }: FormProps) {
  const qc = useQueryClient();
  const keep = useKeepVersions(id);
  const was = asset.max_versions ?? null;
  const [mode, setMode] = useState(keepingOf(was));
  const [n, setN] = useState<number | null>(was || 20);
  const chosen = { usual: null, all: 0, own: n }[mode];
  const { usual, lost } = useLost(id, mode, chosen);
  const saving = useSending("Nothing was changed");
  const send = () =>
    saving.run(() => keep.mutateAsync(chosen), {
      onDone: () => {
        toastWithUndo("Changes saved", () => keep.mutateAsync(was), () => againAsset(qc, id));
        onClose();
      },
    });
  return (
    <OneForm title="Versions to keep" about={asset.name} act="Save" doing="Saving…" saving={saving} dirty={chosen !== was} onClose={onClose} onSubmit={send}>
      <RadioField
        required
        label="How many"
        value={mode}
        onChange={setMode}
        options={[{ value: "usual", label: usual, help: "The usual setting." }, { value: "own", label: "Another number of versions" }, { value: "all", label: "All versions" }]}
      />
      {mode === "own" && <NumberField required label="Number of versions" value={n} onChange={setN} min={1} max={MOST_KEPT} />}
      {lost > 0 && <p role="status">{plural(lost, "old version")} will be deleted permanently when the next version is saved. The version that readers see is always kept.</p>}
    </OneForm>
  );
}

function CopyForm({ thing: { id, asset }, onClose, onNavigate }: FormProps & { onNavigate: (path: string) => void }) {
  const copy = useSaveCopy(id);
  const [name, setName] = useState(`Copy of ${asset.name}`.slice(0, 255));
  const saving = useSending("The copy was not saved");
  const send = () =>
    saving.run(() => copy.mutateAsync(name.trim()), {
      onDone: (made) => {
        toast({ text: `${quoted(made.name)} is saved in your assets`, open: { label: "Open the copy", run: () => onNavigate(`/assets/${encodeURIComponent(made.id)}`) } });
        onClose();
      },
    });
  return (
    <OneForm title="Save a copy" act="Save copy" doing="Copying…" saving={saving} dirty={false} onClose={onClose} onSubmit={send}>
      <p className="text-muted-foreground">The copy belongs to you. Later changes to this asset do not change the copy.</p>
      <TextField required label="Name of the copy" missing="Type a name." max={255} value={name} onChange={setName} />
    </OneForm>
  );
}

interface Props extends FormProps {
  what: AssetDoingHere;
  onNavigate: (path: string) => void;
}

/** The form for what was asked about the asset. */
export function AssetForm({ what, onNavigate, ...form }: Props) {
  switch (what) {
    case "about": return <AboutForm {...form} />;
    case "status": return <StatusForm {...form} />;
    case "verify": return <VerifyForm {...form} />;
    case "readers": return <ReadersForm {...form} />;
    case "keep": return <KeepForm {...form} />;
    case "copy": return <CopyForm {...form} onNavigate={onNavigate} />;
    default: return null;
  }
}
