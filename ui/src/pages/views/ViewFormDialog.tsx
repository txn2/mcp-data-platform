import { useState, type ReactNode } from "react";
import { X } from "lucide-react";
import { ApiError } from "@/api/portal/client";
import { useInfiniteCollections } from "@/api/portal/hooks/collections";
import type { SavedView, ViewDefinition, ViewFilters, ViewLayout, ViewScope } from "@/api/portal/hooks/views";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { CONTENT_TYPES } from "@/pages/assets/browse/assetFilterOptions";
import { LAYOUTS, SORTS, STATUS_LABELS, cleanFilters, filterChips } from "./viewText";

// ViewFormDialog is the one form a view's definition is written in (#2505):
// New view starts empty, Save as view starts from the Assets page's filters,
// Edit filters starts from the view, and a viewer share's recipient sees the
// same panel read only. A refused or failed save keeps everything typed.

export type ViewFormMode = "create" | "edit" | "read";

export const MSG_NAME_REQUIRED = "A view needs a name.";
export const MSG_FORBIDDEN = "Only editors can change this view's filters. Someone changed your access since you opened it.";
export const MSG_FAILED = "The view could not be saved. Your filters are kept here; try again.";

interface Draft {
  name: string;
  description: string;
  filters: ViewFilters;
  sort: string;
  layout: ViewLayout;
}

const EMPTY_DRAFT: Omit<Draft, "filters"> = { name: "", description: "", sort: "updated_at:desc", layout: "grid" };

function draftOf(view?: Partial<SavedView>, filters?: ViewFilters, sort?: string): Draft {
  const d = { ...EMPTY_DRAFT, ...(sort ? { sort } : {}), ...view };
  return { name: d.name, description: d.description, sort: d.sort, layout: d.layout, filters: { ...(view?.filters ?? filters) } };
}

export function ViewFormDialog({
  mode,
  title,
  view,
  initialFilters,
  initialSort,
  sharedNote,
  onSave,
  onDuplicate,
  onClose,
}: {
  mode: ViewFormMode;
  title: string;
  view?: SavedView;
  initialFilters?: ViewFilters;
  initialSort?: string;
  /** Edit mode: said above the buttons when the view is shared. */
  sharedNote?: string;
  onSave?: (def: ViewDefinition) => Promise<unknown>;
  onDuplicate?: () => void;
  onClose: () => void;
}) {
  const [draft, setDraft] = useState<Draft>(() => draftOf(view, initialFilters, initialSort));
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const readOnly = mode === "read";
  const setF = (patch: Partial<ViewFilters>) => setDraft((d) => ({ ...d, filters: { ...d.filters, ...patch } }));

  async function save() {
    if (!draft.name.trim()) {
      setError(MSG_NAME_REQUIRED);
      return;
    }
    setError(null);
    setSaving(true);
    try {
      await onSave?.({
        name: draft.name.trim(),
        description: draft.description.trim(),
        filters: cleanFilters(draft.filters),
        sort: draft.sort,
        layout: draft.layout,
      });
      onClose();
    } catch (e) {
      setError(e instanceof ApiError && e.status === 403 ? MSG_FORBIDDEN : MSG_FAILED);
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[620px]">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>
            {readOnly ? "Only editors can change the filters." : "A view saves filters, not assets. It keeps itself current as assets are added."}
          </DialogDescription>
        </DialogHeader>
        {readOnly ? (
          <ReadOnlyFilters filters={draft.filters} />
        ) : (
          <div className="space-y-4" data-testid="view-form">
            {mode === "create" && <NameFields draft={draft} setDraft={setDraft} nameError={error === MSG_NAME_REQUIRED} />}
            <FilterFields filters={draft.filters} setF={setF} />
            <Field label="Sort">
              <select aria-label="Sort" value={draft.sort} onChange={(e) => setDraft((d) => ({ ...d, sort: e.target.value }))} className={SELECT}>
                {SORTS.map((s) => (
                  <option key={s.value} value={s.value}>{s.label}</option>
                ))}
              </select>
            </Field>
            <Field label="Layout">
              <Segmented
                label="Layout"
                options={LAYOUTS}
                value={draft.layout}
                onChange={(layout) => setDraft((d) => ({ ...d, layout }))}
              />
            </Field>
          </div>
        )}
        <Notes mode={mode} error={error} sharedNote={sharedNote} />
        <FormFooter mode={mode} saving={saving} onSave={() => void save()} onDuplicate={onDuplicate} onClose={onClose} />
      </DialogContent>
    </Dialog>
  );
}

/** What the form says under its fields: a failed save, and who a save reaches. */
function Notes({ mode, error, sharedNote }: { mode: ViewFormMode; error: string | null; sharedNote?: string }) {
  return (
    <>
      {error && error !== MSG_NAME_REQUIRED && (
        <p role="alert" className="rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2 text-sm text-destructive">
          {error}
        </p>
      )}
      {mode === "create" && <p className="text-xs text-muted-foreground">Only you can see this view until you share it.</p>}
      {mode === "edit" && sharedNote && <p className="text-xs text-muted-foreground">{sharedNote}</p>}
    </>
  );
}

function FormFooter({
  mode,
  saving,
  onSave,
  onDuplicate,
  onClose,
}: {
  mode: ViewFormMode;
  saving: boolean;
  onSave: () => void;
  onDuplicate?: () => void;
  onClose: () => void;
}) {
  if (mode === "read") {
    return (
      <DialogFooter>
        {onDuplicate && (
          <Button variant="outline" onClick={onDuplicate}>Duplicate as my view</Button>
        )}
        <Button onClick={onClose}>Close</Button>
      </DialogFooter>
    );
  }
  const label = mode === "create" ? "Save view" : "Save changes";
  return (
    <DialogFooter>
      <Button variant="outline" onClick={onClose}>Cancel</Button>
      <Button onClick={onSave} disabled={saving}>{saving ? "Saving" : label}</Button>
    </DialogFooter>
  );
}

const SELECT = "h-9 w-full rounded-md border bg-background px-2 text-sm";

function Field({ label, children, hint }: { label: string; children: ReactNode; hint?: string }) {
  return (
    <div className="space-y-1.5">
      <p className="text-sm font-medium">{label}</p>
      {children}
      {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
    </div>
  );
}

function NameFields({ draft, setDraft, nameError }: { draft: Draft; setDraft: (f: (d: Draft) => Draft) => void; nameError: boolean }) {
  return (
    <>
      <div className="space-y-1.5">
        <label htmlFor="view-name" className="text-sm font-medium">Name</label>
        <Input
          id="view-name"
          value={draft.name}
          aria-invalid={nameError || undefined}
          onChange={(e) => setDraft((d) => ({ ...d, name: e.target.value }))}
        />
        {nameError && <p className="text-xs text-destructive">{MSG_NAME_REQUIRED}</p>}
      </div>
      <div className="space-y-1.5">
        <label htmlFor="view-description" className="text-sm font-medium">Description (optional)</label>
        <Textarea
          id="view-description"
          rows={2}
          value={draft.description}
          onChange={(e) => setDraft((d) => ({ ...d, description: e.target.value }))}
        />
      </div>
    </>
  );
}

const SCOPES: { value: ViewScope; label: string }[] = [
  { value: "all", label: "Everything I can open" },
  { value: "mine", label: "Mine" },
  { value: "shared", label: "Shared with me" },
];

const STATUSES = [{ value: "", label: "Any" }, ...["draft", "published", "deprecated", "none"].map((v) => ({ value: v, label: STATUS_LABELS[v]! }))];

function FilterFields({ filters: f, setF }: { filters: ViewFilters; setF: (p: Partial<ViewFilters>) => void }) {
  const types = CONTENT_TYPES.filter((t) => t.value !== "");
  const toggleType = (v: string) => {
    const cur = f.content_types ?? [];
    setF({ content_types: cur.includes(v) ? cur.filter((x) => x !== v) : [...cur, v] });
  };
  return (
    <>
      <Field label="Show">
        <Segmented label="Show" options={SCOPES} value={f.scope ?? "all"} onChange={(scope) => setF({ scope })} />
      </Field>
      <Field label="Text">
        <Input aria-label="Text" value={f.q ?? ""} onChange={(e) => setF({ q: e.target.value })} />
      </Field>
      <Field label="Tags">
        <ListInput label="Add a tag" values={f.tags ?? []} onChange={(tags) => setF({ tags })} />
      </Field>
      <Field label="Authors">
        <ListInput label="Add an address" values={f.authors ?? []} onChange={(authors) => setF({ authors })} empty="Anyone" />
      </Field>
      <Field label="Content types">
        <div className="flex flex-wrap gap-3">
          {types.map((t) => (
            <label key={t.value} className="flex items-center gap-1.5 text-sm">
              <input type="checkbox" checked={(f.content_types ?? []).includes(t.value)} onChange={() => toggleType(t.value)} />
              {t.label}
            </label>
          ))}
        </div>
      </Field>
      <Field label="Status">
        <Segmented label="Status" options={STATUSES} value={f.status ?? ""} onChange={(status) => setF({ status })} />
      </Field>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" checked={!!f.verified} onChange={(e) => setF({ verified: e.target.checked })} />
        Verified only
      </label>
      <CollectionField value={f.collection_id ?? ""} onChange={(collection_id) => setF({ collection_id })} />
      <DateRange label="Created" from={f.created_from} to={f.created_to} onChange={(from, to) => setF({ created_from: from, created_to: to })} />
      <DateRange label="Updated" from={f.updated_from} to={f.updated_to} onChange={(from, to) => setF({ updated_from: from, updated_to: to })} />
      <Field label="Source" hint="Matches assets whose recorded provenance read this table or API operation on this connection.">
        <div className="grid gap-2 sm:grid-cols-2">
          <Input aria-label="Connection" placeholder="Connection" value={f.source_connection ?? ""} onChange={(e) => setF({ source_connection: e.target.value })} />
          <Input aria-label="Table or API operation" placeholder="Table or API operation" value={f.source_target ?? ""} onChange={(e) => setF({ source_target: e.target.value })} />
        </div>
      </Field>
    </>
  );
}

function CollectionField({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { data } = useInfiniteCollections({ scope: "all" });
  const rows = data?.data ?? [];
  const known = !value || rows.some((c) => c.id === value);
  return (
    <Field label="Collection">
      <select aria-label="Collection" value={value} onChange={(e) => onChange(e.target.value)} className={SELECT}>
        <option value="">Any</option>
        {!known && <option value={value}>A collection you cannot open</option>}
        {rows.map((c) => (
          <option key={c.id} value={c.id}>{c.name}</option>
        ))}
      </select>
    </Field>
  );
}

/** A date bound as the server stores it: midnight UTC of the day picked. */
function toBound(day: string): string | undefined {
  return day ? `${day}T00:00:00Z` : undefined;
}

function DateRange({ label, from, to, onChange }: { label: string; from?: string; to?: string; onChange: (from?: string, to?: string) => void }) {
  return (
    <Field label={label} hint="From is included; the end day is not.">
      <div className="grid grid-cols-2 gap-2">
        <Input type="date" aria-label={`${label} from`} value={from?.slice(0, 10) ?? ""} onChange={(e) => onChange(toBound(e.target.value), to)} />
        <Input type="date" aria-label={`${label} to`} value={to?.slice(0, 10) ?? ""} onChange={(e) => onChange(from, toBound(e.target.value))} />
      </div>
    </Field>
  );
}

function ListInput({ label, values, onChange, empty }: { label: string; values: string[]; onChange: (v: string[]) => void; empty?: string }) {
  const [text, setText] = useState("");
  const add = () => {
    const v = text.trim();
    if (v && !values.includes(v)) onChange([...values, v]);
    setText("");
  };
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap gap-1.5">
        {values.length === 0 && empty && <span className="text-sm text-muted-foreground">{empty}</span>}
        {values.map((v) => (
          <span key={v} className="inline-flex items-center gap-1 rounded-full bg-muted px-2 py-0.5 text-xs">
            {v}
            <button type="button" aria-label={`Remove ${v}`} onClick={() => onChange(values.filter((x) => x !== v))}>
              <X className="size-3" />
            </button>
          </span>
        ))}
      </div>
      <Input
        aria-label={label}
        placeholder={label}
        value={text}
        onChange={(e) => setText(e.target.value)}
        onBlur={add}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === ",") {
            e.preventDefault();
            add();
          }
        }}
      />
    </div>
  );
}

export function Segmented<T extends string>({
  label,
  options,
  value,
  onChange,
}: {
  label: string;
  options: { value: T; label: string }[];
  value: T;
  onChange: (v: T) => void;
}) {
  return (
    <div role="radiogroup" aria-label={label} className="inline-flex flex-wrap gap-1 rounded-lg bg-muted p-0.5">
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={value === o.value}
          onClick={() => onChange(o.value)}
          className={`min-h-8 rounded-md px-2.5 text-sm ${value === o.value ? "bg-background font-semibold shadow-sm" : "text-muted-foreground"}`}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

function ReadOnlyFilters({ filters }: { filters: ViewFilters }) {
  const chips = filterChips(filters);
  return (
    <div className="space-y-2" data-testid="view-filters-readonly">
      <p className="text-sm font-medium">Filters</p>
      {chips.length === 0 && !filters.collection_id ? (
        <p className="text-sm text-muted-foreground">No filters: every asset you can open.</p>
      ) : (
        <ul className="flex flex-wrap gap-1.5">
          {chips.map((c) => (
            <li key={c} className="rounded-full border px-2.5 py-0.5 text-xs">{c}</li>
          ))}
          {filters.collection_id && <li className="rounded-full border px-2.5 py-0.5 text-xs">Collection filter</li>}
        </ul>
      )}
    </div>
  );
}
