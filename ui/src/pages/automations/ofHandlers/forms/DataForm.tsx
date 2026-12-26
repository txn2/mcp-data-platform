import { useMemo, useState } from "react";
import { FileText, LayoutGrid, Users } from "lucide-react";

import { findPrincipals } from "@/api/automations/endpoints";
import type { FileNow, HandlersOf, OfHandler } from "@/api/automations/of";
import { readHandlerFile } from "@/api/automations/sources";
import { findAssets, type AssetRow } from "@/api/portal/hooks/assetList";
import { findPeople } from "@/api/portal/hooks/collections";
import { findFiles, type FileRow } from "@/api/portal/hooks/resourceList";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { Fact, Facts } from "@/components/ui/values";
import { personItem } from "@/lib/pickerPeople";
import type { PickItem, PickSource } from "@/lib/picker";
import { sayCount, sayWhen } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import type { One } from "../../page/useOne";
import type { FormProps } from "./HandlerForm";
import { CannotStart, EnvironmentField, environmentOf, HandlerWindow, whyNotStart } from "./HandlerWindow";
import { useSaveHandler, type Said } from "./useSaveHandler";

// Each new version of a file starts the automation (#3413).

const MOST_APPROVERS = 20;
const PERSONA = "persona:";
const refOf = ({ kind, id }: Pick<FileNow, "kind" | "id">) => `mcp:${kind}:${id}`;

const ofResource = (f: FileRow): FileNow => ({ kind: "resource", id: f.id, name: f.name, owner: f.uploader_email, version: f.version, folder: [f.library_name, f.path].filter(Boolean).join("/"), saved_at: f.updated_at });
const ofAsset = (a: AssetRow): FileNow => ({ kind: "asset", id: a.id, name: a.name, owner: a.owner_email, version: a.current_version, saved_at: a.updated_at });

type Found = PickItem & { file: FileNow };

interface Reader {
  admin: boolean;
  me: string;
  /** The files that start it already. */
  used: string[];
}

function whyNotFile({ owner }: FileNow, ref: string, { admin, me, used }: Reader): Pick<PickItem, "reason" | "more"> {
  if (used.includes(ref)) return { reason: "Has a data event already" };
  if (admin || !owner || owner.toLowerCase() === me.toLowerCase()) return {};
  return { reason: "Not yours", more: "Only its owner or an administrator can choose it." };
}

function whereIs({ kind, folder }: FileNow): string {
  if (kind === "asset") return "Asset";
  return folder ? `In ${folder.replace(/\//g, " / ")}` : "Not in a folder";
}

function itemOf(file: FileNow, reader: Reader): Found {
  const ref = refOf(file);
  const { owner, version = 0, saved_at: at } = file;
  const not = whyNotFile(file, ref, reader);
  const detail = [whereIs(file), owner && owner !== reader.me && `Owned by ${owner}`, `Version ${sayCount(version)}${at ? `, ${sayWhen(new Date(at))}` : ""}`].filter(Boolean).join(". ");
  return { id: ref, name: file.name, detail, group: file.kind === "asset" ? "Assets" : "Resources", icon: file.kind === "asset" ? LayoutGrid : FileText, file, ...not };
}

/** Resources and assets in one list, and a reference that somebody pasted. */
function useFiles(id: string, reader: Reader): PickSource {
  const { admin, me, used } = reader;
  const all = used.join(" ");
  return useMemo(() => {
    const as = (f: FileNow) => itemOf(f, { admin, me, used: all.split(" ") });
    return {
      word: ["file", "files"],
      placeholder: "Search files, or paste a reference",
      whenEmpty: admin ? "There are no files and no assets yet." : "You own no file and no asset. Upload a file in Resources first.",
      search: async (text, signal) => {
        if (/^mcp:/.test(text.trim())) return readHandlerFile(id, text.trim()).then((f) => ({ items: [{ ...as(f), words: text.trim() }], total: 1 }), () => ({ items: [], total: 0 }));
        const [files, assets] = await Promise.all([findFiles(text, signal), findAssets(text, signal)]);
        return { items: [...files.items.map((f) => as(ofResource(f))), ...assets.items.map((a) => as(ofAsset(a)))], total: files.total + assets.total };
      },
    };
  }, [id, admin, me, all]);
}

/** People and personas. The owner cannot approve what their own automation does. */
function useApprovers(one: One): PickSource {
  const { id, row } = one;
  return useMemo(() => ({
    word: ["person or persona", "people and personas"],
    placeholder: "Search people and personas",
    search: async (text, signal) => {
      const [people, personas] = await Promise.all([findPeople(text, signal), findPrincipals(id, text, signal)]);
      const own = { reason: "Owns the automation, so cannot approve for it" };
      const found = personas.items.filter((p) => p.principal_kind === "persona").map((p): PickItem => ({ id: `${PERSONA}${p.principal}`, name: p.display_name || p.principal, detail: "Everyone with this persona", group: "Personas", icon: Users }));
      return { items: [...people.users.map((u) => ({ ...personItem(u), ...(u.email.toLowerCase() === row.owner?.toLowerCase() && own) })), ...found], total: people.total + found.length };
    },
  }), [id, row.owner]);
}

const known = (who: string, nameOf: (email: string) => string): PickItem => (who.startsWith(PERSONA) ? { id: who, name: who.slice(PERSONA.length), icon: Users } : { id: who, name: nameOf(who), email: who });

const HELP: Record<string, string> = {
  yes: "The code of this automation waits until one of them approves the version. Administrators always can. If nobody is chosen, administrators are asked.",
  library: "A library of this automation may wait until one of them approves the version. Administrators always can. If nobody is chosen, administrators are asked.",
  no: "The code of this automation does not ask for an approval, so nobody is asked. Choose people only if the code asks later.",
};

const readerOf = ({ admin }: One, { handlers }: HandlersOf, me: string): Reader => ({ admin, me, used: handlers.map((h) => h.file).filter((f) => f !== undefined) });

const PARTS: Said = [["Who approves a new version", (h) => (h.approvers ?? []).join(", ")], ["Environment", (h) => h.environment ?? ""]];

function FirstVersion({ file: { version = 0 } }: { file: FileNow }) {
  return <p className="text-xs text-muted-foreground">Version {sayCount(version + 1)} will be the first that starts the automation. It starts once for each new version, also if an assistant or another automation saves it. A version that this automation saves itself does not start it.</p>;
}

interface Draft {
  approvers: string[];
  environment: string;
}

const draftOf = (environments: string[], h?: OfHandler): Draft => ({ approvers: h?.approvers ?? [], environment: environmentOf(environments, h) });

function FileField({ one, of, value, onChange }: Pick<FormProps, "one" | "of"> & { value: Found | null; onChange: (item: Found | null) => void }) {
  const me = useAuthStore((s) => s.user?.email) ?? "";
  const source = useFiles(one.id, readerOf(one, of, me));
  return (
    <>
      <PickOneField label="File" required missing="Choose a file." help={one.admin ? "Any file in Resources, or any asset." : "A file in Resources or an asset that you own."} source={source} known={value ? [value] : []} value={value?.id ?? null} onChange={(_, item) => onChange(item as Found | null)} error={value ? whyNotStart(one) : undefined} />
      {value && <FirstVersion file={value.file} />}
    </>
  );
}

export function DataForm({ one, of, type, now, onClose }: FormProps) {
  const [start] = useState(() => draftOf(of.environments, now));
  const [draft, setDraft] = useState(start);
  const [picked, setPicked] = useState<Found | null>(null);
  const approvers = useApprovers(one);
  const { save, busy, failure, clash } = useSaveHandler({
    automation: one.id, now, parts: PARTS, onClose,
    onTheirs: (theirs) => setDraft(draftOf(of.environments, theirs)),
    say: () => (now ? "Saved" : "The data event is added"),
  });
  const send = () => {
    if (whyNotStart(one)) return;
    const settings = { approvers: draft.approvers, ...(draft.environment && { environment: draft.environment }) };
    if (now) save(settings);
    else if (picked) save({ kind: "data", file: picked.id, ...settings });
  };
  return (
    <HandlerWindow one={one} type={type} now={now} dirty={picked !== null || draft !== start} busy={busy} failure={failure} clash={clash} onClose={onClose} onSave={send}>
      <CannotStart one={one} type={type} what="A new version" />
      {now
        ? <Facts><Fact label="File"><span className="wrap-anywhere">{now.file_now?.name ?? now.file_name}</span><span className="block text-xs text-muted-foreground">For another file, add a new data event.</span></Fact></Facts>
        : <FileField one={one} of={of} value={picked} onChange={setPicked} />}
      <PickManyField label="Who approves a new version" help={HELP[of.asks_approval ?? "no"]} source={approvers} max={MOST_APPROVERS} value={draft.approvers} known={draft.approvers.map((a) => known(a, one.nameOf))} onChange={(list) => setDraft({ ...draft, approvers: list })} />
      <EnvironmentField environments={of.environments} value={draft.environment} onChange={(environment) => setDraft({ ...draft, environment })} />
    </HandlerWindow>
  );
}
