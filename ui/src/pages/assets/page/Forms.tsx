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
  const saving = useSending("Your changes could not be saved");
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
        return `${first.by || "Someone else"} changed this asset while you were editing. Your changes are kept. Saving again overwrites theirs.`;
      },
    });
  return (
    <OneForm title="Edit name, description and tags" act={over ? "Overwrite" : "Save"} doing="Saving…" saving={saving} dirty={name !== asset.name || description !== before.description || tags.join("\n") !== own.join("\n")} onClose={onClose} onSubmit={() => send(over ? undefined : asset.updated_at)}>
      <TextField required label="Name" missing="Enter a name." max={255} value={name} onChange={setName} />
      <TextAreaField label="Description" help="Describe what the asset shows. The description appears in search results for people and assistants." rows={5} max={2000} value={description} onChange={setDescription} />
      <PickManyField label="Tags" help={`Up to ${MOST_TAGS} tags.`} max={MOST_TAGS} source={source} value={tags} onChange={setTags} known={own.map((t) => ({ id: t, name: t }))} />
    </OneForm>
  );
}

const STATUSES: { value: AssetStatusValue | "none"; label: string; help?: string }[] = [
  { value: "published", label: "Published", help: "Ready to use." },
  { value: "draft", label: "Draft", help: "Not finished yet." },
  { value: "deprecated", label: "Outdated", help: "No longer recommended. Your note is shown at the top." },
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
  const saving = useSending("The status could not be changed");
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
    <OneForm title="Set status" act="Set status" doing="Setting…" saving={saving} dirty={value !== was.value || note !== was.note || next !== was.next} onClose={onClose} onSubmit={send}>
      <RadioField required label="Status" value={value} onChange={(v) => set({ value: v })} options={STATUSES} />
      {old && <PickOneField label="Replacement" help="A link to the replacement is shown at the top of this asset." source={source} known={instead && [{ id: instead.id, name: instead.name, icon: LayoutGrid }]} value={next} onChange={(id) => set({ next: id })} />}
      {value !== "none" && <TextAreaField label="Note" help={old ? "Explain why, or what to use instead." : undefined} max={500} value={note} onChange={(v) => set({ note: v })} />}
    </OneForm>
  );
}

const DAY = 86_400_000;
const PERIODS = [
  { value: "30", label: "30 days" },
  { value: "90", label: "90 days" },
  { value: "365", label: "1 year" },
  { value: "none", label: "No expiration" },
  { value: "own", label: "Custom date" },
];

const dayFrom = (days: number) => new Date(Date.now() + days * DAY).toISOString().slice(0, 10);

function VerifyForm({ thing: { id, asset }, onClose }: FormProps) {
  const verify = useVerifyAsset();
  const unverify = useUnverifyAsset();
  const [note, setNote] = useState("");
  const [period, setPeriod] = useState("90");
  const [last, setLast] = useState("");
  const saving = useSending("The asset could not be verified");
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
      <p className="text-muted-foreground">You are verifying version {asset.current_version}, the latest version. Your name and the date are shown. If the asset changes later, it is marked “Changed since verified”.</p>
      <TextAreaField label="What you checked" max={500} value={note} onChange={setNote} />
      <ListField required label="Valid for" help={period !== "own" && day ? `Until ${sayDate(new Date(`${day}T12:00:00`))}.` : undefined} value={period} onChange={setPeriod} options={PERIODS} />
      {period === "own" && <DateField required label="Expiration date" value={last} onChange={setLast} check={(v) => (v && v < dayFrom(0) ? "Select today or a later date." : "")} />}
    </OneForm>
  );
}

function ReadersForm({ thing: { id, asset, versions = [] }, onClose }: FormProps) {
  const see = useReadersSee(id);
  const start = asset.published_version ? asset.published_version : null;
  const [mode, setMode] = useState<"newest" | "one">(start ? "one" : "newest");
  const [version, setVersion] = useState(String(start ?? asset.current_version));
  const saving = useSending("The version could not be changed");
  const chosen = mode === "one" ? Number(version) : null;
  const send = () =>
    saving.run(() => see.mutateAsync(chosen), {
      onDone: () => {
        toastWithUndo(chosen ? `Readers see version ${chosen}` : "Readers see the latest version", () => see.mutateAsync(start), () => {});
        onClose();
      },
    });
  const offered = versions.map((v) => ({ value: String(v.version), label: `Version ${v.version}${v.version === asset.current_version ? " (latest)" : ""}`, help: v.change_summary }));
  return (
    <OneForm title="Version shown to readers" about={asset.name} act="Save" doing="Saving…" saving={saving} dirty={chosen !== start} onClose={onClose} onSubmit={send}>
      <RadioField
        required
        label="Version"
        value={mode}
        onChange={setMode}
        options={[{ value: "newest", label: "Always the latest version", help: "New versions are shown to readers as soon as they are saved." }, { value: "one", label: "A specific version", help: "Readers see this version until you change it." }]}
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
  return { usual: usual?.keep ? `Default: latest ${plural(usual.keep, "version")}` : "Default", lost: said?.deletes ?? 0 };
}

function KeepForm({ thing: { id, asset }, onClose }: FormProps) {
  const qc = useQueryClient();
  const keep = useKeepVersions(id);
  const was = asset.max_versions ?? null;
  const [mode, setMode] = useState(keepingOf(was));
  const [n, setN] = useState<number | null>(was || 20);
  const chosen = { usual: null, all: 0, own: n }[mode];
  const { usual, lost } = useLost(id, mode, chosen);
  const saving = useSending("The version could not be changed");
  const send = () =>
    saving.run(() => keep.mutateAsync(chosen), {
      onDone: () => {
        toastWithUndo("Changes saved", () => keep.mutateAsync(was), () => againAsset(qc, id));
        onClose();
      },
    });
  return (
    <OneForm title="Version history limit" about={asset.name} act="Save" doing="Saving…" saving={saving} dirty={chosen !== was} onClose={onClose} onSubmit={send}>
      <RadioField
        required
        label="Versions to keep"
        value={mode}
        onChange={setMode}
        options={[{ value: "usual", label: usual, help: "The default setting." }, { value: "own", label: "Custom number" }, { value: "all", label: "All versions" }]}
      />
      {mode === "own" && <NumberField required label="Number of versions" value={n} onChange={setN} min={1} max={MOST_KEPT} />}
      {lost > 0 && <p role="status">{plural(lost, "old version")} will be deleted permanently when the next version is saved. The version shown to readers is always kept.</p>}
    </OneForm>
  );
}

function CopyForm({ thing: { id, asset }, onClose, onNavigate }: FormProps & { onNavigate: (path: string) => void }) {
  const copy = useSaveCopy(id);
  const [name, setName] = useState(`Copy of ${asset.name}`.slice(0, 255));
  const saving = useSending("The copy could not be saved");
  const send = () =>
    saving.run(() => copy.mutateAsync(name.trim()), {
      onDone: (made) => {
        toast({ text: `${quoted(made.name)} was saved to your assets`, open: { label: "Open copy", run: () => onNavigate(`/assets/${encodeURIComponent(made.id)}`) } });
        onClose();
      },
    });
  return (
    <OneForm title="Save a copy" act="Save copy" doing="Copying…" saving={saving} dirty={false} onClose={onClose} onSubmit={send}>
      <p className="text-muted-foreground">You will own the copy. Later changes to this asset do not affect it.</p>
      <TextField required label="Name" missing="Enter a name." max={255} value={name} onChange={setName} />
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
