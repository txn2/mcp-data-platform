import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { EffectiveAccess } from "@/api/admin/types";
import { resolvePortal, type ResolvedPortal } from "@/lib/portalAccess";
import { usePersonaFolderGrants } from "@/api/resources/folderGrants";
import { EditorSection } from "./sections";
import type { PersonaDraft } from "./types";

type Leveled = "assets" | "resources" | "knowledge" | "catalog" | "apis" | "scratch_tables" | "external_files";
type Switch = "feedback" | "prompts" | "automations" | "sites" | "search" | "memory" | "download" | "history" | "verify_assets";

// The leveled areas, each with the choices its dropdown offers, lowest first,
// and the line naming what governs the AI side of it (#2225, #2257).
const LEVELED: { key: Leveled; label: string; help?: string; options: { value: string; label: string }[] }[] = [
  {
    key: "assets",
    label: "Assets and collections",
    options: [
      { value: "shared", label: "Shared with them" },
      { value: "own", label: "Their own and shared" },
    ],
  },
  {
    key: "resources",
    label: "Resources",
    help: "An AI client's MCP resources are not governed by this.",
    options: [
      { value: "none", label: "None" },
      { value: "shared", label: "Read only: own, persona and Global folders" },
      { value: "own", label: "Own folder, read and write; Global, read" },
      { value: "persona", label: "Own and persona folders, read and write; Global, read" },
    ],
  },
  {
    key: "knowledge",
    label: "Knowledge pages",
    help: "The AI assistant edits knowledge through apply_knowledge, a tool.",
    options: [
      { value: "none", label: "None" },
      { value: "read", label: "Read" },
      { value: "write", label: "Edit" },
    ],
  },
  {
    key: "catalog",
    label: "Catalog",
    help: "The AI assistant edits the catalog through apply_knowledge, a tool.",
    options: [
      { value: "none", label: "None" },
      { value: "read", label: "Read" },
      { value: "write", label: "Edit" },
    ],
  },
  {
    key: "apis",
    label: "APIs",
    help: "The AI assistant calls APIs through api_invoke_endpoint, under Tools and API endpoints.",
    options: [
      { value: "none", label: "None" },
      { value: "browse", label: "Browse" },
    ],
  },
  {
    key: "scratch_tables",
    label: "Scratch tables",
    help: "The tables are still on the persona's connections; SQL through trino_execute is a tool.",
    options: [
      { value: "none", label: "None" },
      { value: "list", label: "List" },
      { value: "register", label: "List and register" },
    ],
  },
  {
    key: "external_files",
    label: "External files",
    help: "Every external person's own folder. View lists and opens them; Manage also renames, adds versions, moves, deletes and shares their files.",
    options: [
      { value: "none", label: "None" },
      { value: "view", label: "View" },
      { value: "manage", label: "Manage" },
    ],
  },
];

const SWITCHES: { key: Switch; label: string; help: string }[] = [
  { key: "feedback", label: "Feedback", help: "Threads, comments and sign-off" },
  { key: "prompts", label: "Prompts", help: "The prompt library. An AI client's MCP prompts are not governed by this." },
  { key: "automations", label: "Automations", help: "Automations in the portal. The AI assistant runs them through run_script, a tool." },
  { key: "sites", label: "Sites", help: "Sites in the portal. Someone given view access to a site opens it without this." },
  { key: "search", label: "Search", help: "The portal's search" },
  { key: "memory", label: "Memory", help: "Memory and insights in the portal. memory_manage is a tool." },
  { key: "download", label: "PDF export", help: "Export an asset or a file as PDF" },
  {
    key: "history",
    label: "Earlier versions",
    help: "An asset's earlier versions, for people it is shared with as viewer. Its owner, its editors and administrators always see them.",
  },
  {
    key: "verify_assets",
    label: "Can verify assets",
    help: "Members can mark an asset they can open as Verified, and remove verification. Administrators can always verify.",
  },
];

// What External leaves an external persona's people choosing between for
// Resources (#2290): none, reading their own folder, or reading it and
// uploading to it (#2744). Whether they upload is chosen here, on the row an
// administrator reads for files, rather than by a separate switch further
// down the section, where two administrators did not find it.
const EXTERNAL_UPLOAD = "upload";
const EXTERNAL_RESOURCES = [
  { value: "none", label: "None" },
  { value: "shared", label: "Read their own folder" },
  { value: EXTERNAL_UPLOAD, label: "Read and upload to their own folder" },
];

// EXTERNAL_RESOURCES_NOTE is what each external Resources choice gives.
const EXTERNAL_RESOURCES_NOTE: Record<string, string> = {
  none: "No Resources page, and no files.",
  shared: "They read their own folder and what is shared with them. They cannot upload; choose Read and upload to let them.",
  [EXTERNAL_UPLOAD]:
    "They upload files to their own folder and read what is shared with them. People whose persona has External files, and administrators, see what they upload.",
};

/** externalResourcesValue is the external Resources choice a portal setting reads as. */
export function externalResourcesValue(p: Pick<ResolvedPortal, "resources" | "uploads">): string {
  if (p.resources === "none") return "none";
  return p.uploads ? EXTERNAL_UPLOAD : "shared";
}

/** externalResourcesPatch is the portal setting an external Resources choice saves. */
export function externalResourcesPatch(value: string): Partial<ResolvedPortal> {
  if (value === "none") return { resources: "none", uploads: false };
  return { resources: "shared", uploads: value === EXTERNAL_UPLOAD };
}

function optionLabel(key: Leveled, value: string): string {
  return LEVELED.find((a) => a.key === key)?.options.find((o) => o.value === value)?.label ?? value;
}

function switchText(on: boolean): string {
  return on ? "On" : "Off";
}

// PortalAccessSection is what the persona's people may do in the portal,
// one setting per area (#2225), enforced on the portal's pages and API. An
// external persona's limits lock the rows they set, showing the saved choice
// beside what applies (#2257); an administrator has every area.
export function PortalAccessSection({
  draft,
  onUpdate,
  report,
  isReadOnly,
}: {
  draft: PersonaDraft;
  onUpdate: (partial: Partial<PersonaDraft>) => void;
  report: EffectiveAccess | undefined;
  isReadOnly: boolean;
}) {
  const ctx: RowContext = {
    draft,
    set: (partial) => onUpdate({ portal: { ...draft.portal, ...partial } }),
    effective: report ? resolvePortal(report.portal.effective) : draft.portal,
    capped: new Set(report?.portal.capped_by_external ?? []),
    disabled: isReadOnly || !!report?.is_admin,
  };
  return (
    <EditorSection
      id="portal"
      title="Portal access"
      governs="Enforced on the portal's pages and the portal API. It does not change what an AI client reaches."
    >
      {report?.is_admin && <p className="mb-4 text-xs text-muted-foreground">Administrators have every area, whatever is set here.</p>}
      <fieldset disabled={ctx.disabled} className="max-w-3xl space-y-4">
        {LEVELED.map((area) => (
          <LeveledRow key={area.key} area={area} ctx={ctx} />
        ))}
        <div className="space-y-3 pt-2">
          {SWITCHES.map((sw) => (
            <SwitchRow key={sw.key} sw={sw} ctx={ctx} />
          ))}
          <SharingRow draft={draft} onUpdate={onUpdate} disabled={ctx.disabled} />
          <MessagePeopleRow draft={draft} onUpdate={onUpdate} disabled={ctx.disabled} report={report} />
        </div>
        {!draft.external && <GlobalWritesRow persona={draft.name} blocked={blocksUploads(ctx.effective)} />}
      </fieldset>
    </EditorSection>
  );
}

interface RowContext {
  draft: PersonaDraft;
  set: (partial: Partial<ResolvedPortal>) => void;
  effective: ResolvedPortal;
  capped: Set<string>;
  disabled: boolean;
}

/** cappedNote is the line under a row External set, or undefined. */
function cappedNote(ctx: RowContext, key: string, saved: string, applied: string): string | undefined {
  return ctx.capped.has(key) ? `Set by External: ${applied}. Saved choice: ${saved}.` : undefined;
}

/** leveledValue is what a leveled row shows: what applies when External set it. */
function leveledValue(area: Leveled, ctx: RowContext, locked: boolean, externalResources: boolean): string {
  if (locked) return ctx.effective[area];
  // An external persona chooses between none, reading its folder and
  // uploading to it; the saved level and uploads read as one of those.
  if (externalResources) return externalResourcesValue(ctx.draft.portal);
  return ctx.draft.portal[area];
}

function LeveledRow({ area, ctx }: { area: (typeof LEVELED)[number]; ctx: RowContext }) {
  const externalResources = ctx.draft.external && area.key === "resources";
  const locked = ctx.capped.has(area.key) && !externalResources;
  const options = externalResources ? EXTERNAL_RESOURCES : area.options;
  const note = cappedNote(ctx, area.key, optionLabel(area.key, ctx.draft.portal[area.key]), optionLabel(area.key, ctx.effective[area.key]));
  return (
    <div className="grid gap-1 sm:grid-cols-[12rem_minmax(0,1fr)] sm:items-start">
      <label htmlFor={`persona-portal-${area.key}`} className="pt-1.5 text-sm font-medium">
        {area.label}
      </label>
      <div>
        <Select
          value={leveledValue(area.key, ctx, locked, externalResources)}
          onValueChange={(v) =>
            ctx.set(externalResources ? externalResourcesPatch(v) : ({ [area.key]: v } as Partial<ResolvedPortal>))
          }
          disabled={ctx.disabled || locked}
        >
          <SelectTrigger id={`persona-portal-${area.key}`} size="sm" className="h-8 w-full max-w-md" aria-label={area.label}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {(locked ? area.options : options).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <RowNotes
          area={area}
          note={note ?? (externalResources ? EXTERNAL_RESOURCES_NOTE[externalResourcesValue(ctx.draft.portal)] : undefined)}
          name={ctx.draft.name}
        />
      </div>
    </div>
  );
}

function RowNotes({ area, note, name }: { area: (typeof LEVELED)[number]; note: string | undefined; name: string }) {
  return (
    <>
      {note && <p className="mt-1 text-xs text-muted-foreground">{note}</p>}
      {area.help && <p className="mt-1 text-xs text-muted-foreground">{area.help}</p>}
      {area.key === "resources" && (
        <p className="mt-1 text-xs text-muted-foreground" data-testid="persona-folder-writers">
          At "Own and persona folders" everyone in {name ? `the ${name} persona` : "the persona"} adds, replaces and deletes
          files in the persona's folder. At "Own folder" they don't see the persona's folder; at "Read only" they read it.
          Administrators write every folder.
        </p>
      )}
    </>
  );
}

function SwitchRow({ sw, ctx }: { sw: (typeof SWITCHES)[number]; ctx: RowContext }) {
  const locked = ctx.capped.has(sw.key);
  const note = cappedNote(ctx, sw.key, switchText(ctx.draft.portal[sw.key]), switchText(ctx.effective[sw.key]));
  return (
    <label className="flex items-start gap-2 text-sm">
      <input
        type="checkbox"
        className="mt-0.5"
        checked={locked ? ctx.effective[sw.key] : ctx.draft.portal[sw.key]}
        disabled={ctx.disabled || locked}
        onChange={(e) => ctx.set({ [sw.key]: e.target.checked } as Partial<ResolvedPortal>)}
      />
      <span>
        <span className="font-medium">{sw.label}</span>
        <span className="block text-xs text-muted-foreground">{note ?? sw.help}</span>
      </span>
    </label>
  );
}

function SharingRow({
  draft,
  onUpdate,
  disabled,
}: {
  draft: PersonaDraft;
  onUpdate: (partial: Partial<PersonaDraft>) => void;
  disabled: boolean;
}) {
  return (
    <label className="flex items-start gap-2 text-sm">
      <input
        type="checkbox"
        className="mt-0.5"
        checked={draft.external ? false : draft.allowSharing}
        disabled={disabled || draft.external}
        onChange={(e) => onUpdate({ allowSharing: e.target.checked })}
      />
      <span>
        <span className="font-medium">Sharing</span>
        <span className="block text-xs text-muted-foreground">
          {draft.external
            ? `Set by External: Off. Saved choice: ${switchText(draft.allowSharing)}.`
            : "Share what they own with a person, a persona or a channel"}
        </span>
      </span>
    </label>
  );
}

// MessagePeopleRow is whether the persona's people may write to others by
// name (#3044). Off until an administrator turns it on.
function MessagePeopleRow({
  draft,
  onUpdate,
  disabled,
  report,
}: {
  draft: PersonaDraft;
  onUpdate: (partial: Partial<PersonaDraft>) => void;
  disabled: boolean;
  report: EffectiveAccess | undefined;
}) {
  const cap = report?.people_per_hour ? ` Up to ${report.people_per_hour} people an hour.` : "";
  return (
    <label className="flex items-start gap-2 text-sm">
      <input
        type="checkbox"
        className="mt-0.5"
        checked={report?.is_admin || (!draft.external && draft.messagePeople)}
        disabled={disabled || draft.external}
        onChange={(e) => onUpdate({ messagePeople: e.target.checked })}
      />
      <span>
        <span className="font-medium">Message people</span>
        <span className="block text-xs text-muted-foreground">
          {draft.external
            ? `Set by External: Off. Saved choice: ${switchText(draft.messagePeople)}.`
            : `Send messages and reports to other users by name, from the assistant or an automation.${cap}`}
        </span>
      </span>
    </label>
  );
}

/** blocksUploads reports whether a persona's Resources level allows no write at all (#2684). */
function blocksUploads(p: ResolvedPortal): boolean {
  return p.resources === "none" || (p.resources === "shared" && !p.uploads);
}

// GlobalWritesRow lists the Global folders this persona writes through a
// grant (#2684); they are changed from the folder's Permissions. A level that
// allows no upload is a ceiling no grant overrides, and the row says so.
function GlobalWritesRow({ persona, blocked }: { persona: string; blocked: boolean }) {
  const { data } = usePersonaFolderGrants(persona);
  if (!data || data.length === 0) return null;
  return (
    <div className="grid gap-2 pt-2 text-sm sm:grid-cols-[12rem_1fr]" data-testid="persona-global-writes">
      <span className="text-muted-foreground">Writes in Global</span>
      <div className="space-y-1">
        {data.map((g) => (
          <div key={g.id} className="flex gap-2">
            <span className="font-mono">{g.folder}</span>
            <span className="text-xs text-muted-foreground">granted by {g.created_by}</span>
          </div>
        ))}
        {blocked ? (
          <p className="text-xs text-amber-700 dark:text-amber-300">
            Not in effect: this persona's Resources level does not allow uploads, which no grant overrides.
          </p>
        ) : (
          <p className="text-xs text-muted-foreground">Change these from the folder's Permissions in Resources, under Global.</p>
        )}
      </div>
    </div>
  );
}
