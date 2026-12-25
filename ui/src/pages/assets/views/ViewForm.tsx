import { useMemo, useState, type ReactNode } from "react";
import { Database, FolderOpen, Table2 } from "lucide-react";

import { useAssetList } from "@/api/portal/hooks/assetList";
import { changedSince } from "@/api/changes";
import { questionOf, saveView, useMakeView, useSaveView, useViewsOfAssets, type ViewQuestion, type ViewRow } from "@/api/portal/hooks/viewList";
import type { ViewLayout } from "@/api/portal/hooks/views";
import { Button } from "@/components/ui/button";
import { CheckField, ChecksField, ListField, SegmentField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import type { FilterChoice } from "@/components/ui/list-filters";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { readDays, writeDays, type ListState } from "@/lib/list";
import type { PickItem, PickSource } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { useDebounced } from "@/lib/useDebounced";
import { plural, sayCount } from "@/lib/values";
import { useTagSource } from "../parts/tagSource";
import { KIND_WORD, quoted, STATUS } from "../parts/words";
import { LAYOUTS } from "./viewWords";

type Filters = Record<string, string[]>;

/** What a view is while it is being filled in. */
export interface ViewDraft {
  name: string;
  purpose: string;
  q: string;
  filters: Filters;
  sort: ListState["sort"];
  layout: ViewLayout;
}

export type ViewFormMode = "new" | "edit" | "filters" | "duplicate";

interface FieldsProps {
  draft: ViewDraft;
  set: (part: Partial<ViewDraft>) => void;
  choices: (filter: string, name?: (value: string) => string | undefined) => FilterChoice[];
}

const items = (choices: FilterChoice[], more?: Partial<PickItem>): PickItem[] => choices.map((c) => ({ id: c.value, name: c.label ?? c.value, detail: c.count === undefined ? undefined : plural(c.count, "asset"), ...more }));

function Facet({ id, label, word, help, icon, draft: { filters }, set, choices, name }: Pick<FieldsProps, "draft" | "set" | "choices"> & { id: string; label: string; word: [string, string]; help?: string; icon?: PickItem["icon"]; name?: (value: string) => string | undefined }) {
  const offered = items(choices(id, name), { icon });
  const value = filters[id] ?? [];
  const source: PickSource = { word, placeholder: `Search ${word[1]}`, items: offered, whenEmpty: `None of these assets has ${word[0]}s.` };
  return <PickManyField label={label} help={help} source={source} known={value.map((v) => offered.find((o) => o.id === v) ?? { id: v, name: name?.(v) ?? v })} value={value} onChange={(v) => set({ filters: { ...filters, [id]: v } })} />;
}

const PERIODS = [
  { value: "any", label: "Any time" },
  { value: "7d", label: "In the last 7 days" },
  { value: "30d", label: "In the last 30 days" },
  { value: "90d", label: "In the last 90 days" },
  { value: "own", label: "Choose dates" },
];

/** A period, or the first and the last day of one. */
function Time({ id, label, draft: { filters }, set }: Pick<FieldsProps, "draft" | "set"> & { id: "created" | "updated"; label: string }) {
  const [value = ""] = filters[id] ?? [];
  const days = readDays(value);
  const [own, setOwn] = useState(Boolean(days));
  const now = own ? "own" : PERIODS.some((p) => p.value === value) ? value : "any";
  const put = (v: string[]) => set({ filters: { ...filters, [id]: v } });
  const choose = (v: string) => {
    setOwn(v === "own");
    put(v === "own" || v === "any" ? [] : [v]);
  };
  const { from, to } = days ?? { from: "", to: "" };
  return (
    <div className="grid gap-2">
      <ListField required label={label} value={now} onChange={choose} options={PERIODS} />
      {own && (
        <div className="grid grid-cols-2 gap-3">
          <DateField label="First day" value={from} onChange={(v) => put(writeDays(v, to))} />
          <DateField label="Last day" value={to} onChange={(v) => put(writeDays(from, v))} check={(v) => (v && from && v < from ? "The last day is before the first." : "")} />
          <p className="col-span-2 text-muted-foreground">Both days are included.</p>
        </div>
      )}
    </div>
  );
}

/** The server names a collection that the reader cannot open by the view alone, and takes that back as it is. */
const closedCollection = (value: string) => (value.startsWith("view:") ? "A collection you cannot open" : undefined);

const MORE = ["collection", "project", "created", "updated", "connection", "source"];

function MoreFields(props: FieldsProps) {
  const { draft: { filters }, choices } = props;
  const [open, setOpen] = useState(() => MORE.some((id) => filters[id]?.length));
  if (!open) return <div><Button type="button" variant="outline" aria-expanded={false} onClick={() => setOpen(true)}>More filters</Button> <span className="text-muted-foreground">Collections, projects, dates and data source.</span></div>;
  return (
    <>
      <Facet {...props} id="collection" label="Collections" word={["collection", "collections"]} icon={FolderOpen} name={closedCollection} />
      {choices("project").length > 0 && <Facet {...props} id="project" label="Projects" word={["project", "projects"]} />}
      <Time {...props} id="created" label="Created" />
      <Time {...props} id="updated" label="Updated" />
      <Facet {...props} id="connection" label="Data source" word={["connection", "connections"]} icon={Database} help="Assets made from data on any of these connections." />
      {(filters.connection?.length || filters.source?.length) ? <Facet {...props} id="source" label="Table or API operation" word={["table", "tables"]} icon={Table2} help="Leave empty to include every table and operation." /> : null}
    </>
  );
}

const SCOPES = [{ value: "", label: "All" }, { value: "mine", label: "Mine" }, { value: "shared", label: "Shared with me" }];
const STATUSES = (["published", "draft", "deprecated", "none"] as const).map((value) => ({ value, label: STATUS[value].word }));
const ORDERS = [
  { value: "-updated", label: "Updated, newest first" }, { value: "updated", label: "Updated, oldest first" },
  { value: "-created", label: "Created, newest first" }, { value: "created", label: "Created, oldest first" },
  { value: "name", label: "Name, A to Z" }, { value: "-name", label: "Name, Z to A" },
  { value: "-size", label: "Size, largest first" }, { value: "owner", label: "Owner, A to Z" }, { value: "kind", label: "Kind, A to Z" },
];
const sortText = (sort: ViewDraft["sort"]) => (sort ? `${sort.dir === "desc" ? "-" : ""}${sort.key}` : "-updated");
const readSort = (text: string): ViewDraft["sort"] => ({ key: text.replace("-", ""), dir: text.startsWith("-") ? "desc" : "asc" });

function WhichAssets(props: FieldsProps) {
  const { draft, set } = props;
  const { filters, q } = draft;
  const tags = useTagSource(false);
  const put = (id: string, v: string[]) => set({ filters: { ...filters, [id]: v } });
  // A view made from a list can hold "any of these tags". The form asks for all of them.
  const any = Boolean(filters.tag?.length);
  const tagId = any ? "tag" : "every_tag";
  return (
    <>
      <SegmentField required label="Whose assets" value={filters.scope?.[0] ?? ""} onChange={(v) => put("scope", v ? [v] : [])} options={SCOPES} />
      <TextField label="Search for" help="Finds words in the name, description, tags and owner." max={500} value={q} onChange={(v) => set({ q: v })} />
      <PickManyField label="Tags" help={any ? "Assets that have any of these tags." : "Assets that have all of these tags."} max={50} source={tags} value={filters[tagId] ?? []} onChange={(v) => put(tagId, v)} />
      <Facet {...props} id="owner" label="Owners" word={["owner", "owners"]} help="Assets owned by any of these people." />
      <Facet {...props} id="kind" label="Kinds" word={["kind", "kinds"]} name={(v) => KIND_WORD[v]} />
      <ChecksField label="Status" value={(filters.status ?? []) as (typeof STATUSES)[number]["value"][]} onChange={(v) => put("status", v)} options={STATUSES} />
      <CheckField label="Only verified assets" value={Boolean(filters.verified?.length)} onChange={(on) => put("verified", on ? ["yes"] : [])} />
      <MoreFields {...props} />
    </>
  );
}

const asList = ({ q, filters, sort }: Pick<ViewDraft, "q" | "filters" | "sort">): ListState => ({ q, filters, sort, flipped: [], page: 1, layout: "rows", view: null });

/** How many assets match what is filled in now, and what each field can be narrowed to. */
function useMatching(draft: ViewDraft) {
  const { q, filters, sort } = draft;
  const asked = useDebounced(useMemo(() => asList({ q, filters, sort }), [q, filters, sort]), 250);
  const list = useAssetList(asked);
  const n = list.load === "loading" ? null : list.total;
  const says = list.load === "failed" ? "How many match is not known now" : n === null ? "Counting…" : n === 0 ? "No asset matches now" : `${plural(n, "asset matches", "assets match")} now`;
  return { says, choices: list.choices };
}

const TITLES: Record<ViewFormMode, string> = { new: "New view", edit: "Edit view", filters: "Edit filters", duplicate: "Duplicate view" };

/** What the button does, and what it says while it does it. */
const actOf = (mode: ViewFormMode, shared: boolean): [string, string] => {
  if (mode === "new" || mode === "duplicate") return ["Create view", "Creating…"];
  return [shared ? "Save for everyone" : "Save", "Saving…"];
};

interface FormProps {
  mode: ViewFormMode;
  start: ViewDraft;
  /** The view that is changed or copied. */
  view?: ViewRow;
  onClose: () => void;
  onSaved: (view: ViewRow) => void;
}

const sentOf = (d: ViewDraft): { name: string; description: string; list: ViewQuestion; layout: ViewLayout } => ({ name: d.name.trim(), description: d.purpose.trim(), list: questionOf(d), layout: d.layout });

/** Saves what the form holds: a new view, or changes to one, with a way back. */
function useKeep({ mode, view, onSaved }: Pick<FormProps, "mode" | "view" | "onSaved">, draft: ViewDraft) {
  const make = useMakeView();
  const save = useSaveView();
  const sent = sentOf(draft);
  const changes = view && (mode === "edit" || mode === "filters");
  const run = (over = false) => {
    if (!changes) {
      make.mutate(sent, { onSuccess: (v) => { toast({ text: `View ${quoted(v.name)} created` }); onSaved(v); } });
      return;
    }
    const { name, description, layout, list } = view;
    save.mutate({ id: view.id, since: over ? undefined : view.updated_at, ...sent }, {
      onSuccess: (v) => {
        toast({ text: `View ${quoted(v.name)} saved`, undo: () => { saveView({ id: v.id, name, description, layout, list }).then(onSaved, (e: Error) => toast({ text: `It could not be undone: ${e.message}` })); } });
        onSaved(v);
      },
    });
  };
  const failed = make.error ?? save.error;
  const first = changedSince(failed);
  return { run, busy: make.isPending || save.isPending, failed, first };
}

function Failure({ failed, first, onOver }: { failed: Error; first: ReturnType<typeof changedSince>; onOver: () => void }): ReactNode {
  if (first) {
    return (
      <Note tone="warn" title={`${first.by || "Somebody else"} changed this view while you were editing.`}>
        Your changes are still here. Saving replaces theirs.
        <div><Button type="button" variant="link" className="px-0" onClick={onOver}>Save mine</Button></div>
      </Note>
    );
  }
  return <Note tone="error">The view was not saved. {failed.message}</Note>;
}

/** Whether other people open this view too. */
export const isShared = (view?: ViewRow) => Boolean(view && (!view.mine || (view.shared_with && (view.shared_with.people || view.shared_with.personas || view.shared_with.everyone))));

const aboutOf = (mode: FormProps["mode"], view?: ViewRow) => {
  if (mode === "new") return "A view is a saved set of filters. It always shows the assets that match now.";
  return mode === "duplicate" ? "You get your own copy. The first view does not change." : quoted(view!.name);
};

/** The filters of a view that a copy goes without. */
function NotCopied({ view }: { view?: ViewRow }) {
  const hidden = view?.list?.hidden_collections ?? 0;
  if (hidden === 0) return null;
  const title = hidden === 1 ? "One filter is not copied, because it uses a collection that you cannot open." : `${sayCount(hidden)} filters are not copied, because they use collections that you cannot open.`;
  return <Note tone="warn" title={title}>The new view can show more assets.</Note>;
}

/** The view that is changed, which may keep its own name. */
const keptName = (mode: FormProps["mode"], view?: ViewRow) => (mode === "edit" ? view?.id : undefined);

/** The orders to choose from, with the one it has now where that is none of them. */
const ordersFor = (now: string) => (ORDERS.some((o) => o.value === now) ? ORDERS : [{ value: now, label: "As it is now" }, ...ORDERS]);

/** What it is called and what it is for. */
function Named({ draft, set, own }: { draft: ViewDraft; set: (part: Partial<ViewDraft>) => void; /** The view that is changed, which keeps its own name. */ own?: string }) {
  const { data: every = [] } = useViewsOfAssets();
  const taken = (text: string) => every.some((v) => v.mine && v.id !== own && v.name.toLowerCase() === text.trim().toLowerCase());
  return (
    <>
      <TextField label="Name" required max={200} missing="Type a name for the view." check={(v) => (taken(v) ? "You already have a view with this name." : "")} value={draft.name} onChange={(name) => set({ name })} />
      <TextAreaField label="Purpose" rows={2} max={2000} help="Shown at the top of the view." value={draft.purpose} onChange={(purpose) => set({ purpose })} />
      <h3 className="border-t pt-4 text-base font-semibold">Which assets</h3>
    </>
  );
}

/** Makes a view, or changes one. How many assets match is said while it is filled in. */
export function ViewForm({ mode, start, view, onClose, onSaved }: FormProps) {
  const [draft, setDraft] = useState(start);
  const set = (part: Partial<ViewDraft>) => setDraft((d) => ({ ...d, ...part }));
  const { says, choices } = useMatching(draft);
  const keep = useKeep({ mode, view, onSaved }, draft);
  const shared = (mode === "edit" || mode === "filters") && isShared(view);
  const [act, doing] = actOf(mode, shared);
  return (
    <Sheet
      open
      onClose={onClose}
      title={TITLES[mode]}
      about={aboutOf(mode, view)}
      dirty={JSON.stringify(sentOf(draft)) !== JSON.stringify(sentOf(start))}
      busy={keep.busy}
      failure={keep.failed && !keep.busy && <Failure failed={keep.failed} first={keep.first} onOver={() => keep.run(true)} />}
      onSubmit={() => keep.run()}
      footer={(
        <>
          <span role="status" className="min-w-0 flex-1 self-center text-muted-foreground max-md:basis-full">{says}</span>
          <Button type="button" variant="outline" disabled={keep.busy} onClick={onClose}>Cancel</Button>
          <Button type="submit" busy={keep.busy && doing}>{act}</Button>
        </>
      )}
    >
      {shared && <Note title="Other people use this view.">Your changes apply to everyone who can open it.</Note>}
      {mode === "duplicate" && <NotCopied view={view} />}
      {mode !== "filters" && <Named draft={draft} set={set} own={keptName(mode, view)} />}
      <WhichAssets draft={draft} set={set} choices={choices} />
      <h3 className="border-t pt-4 text-base font-semibold">How to show them</h3>
      <ListField required label="Order" value={sortText(draft.sort)} onChange={(v) => set({ sort: readSort(v) })} options={ordersFor(sortText(draft.sort))} />
      <ListField required label="Layout" value={draft.layout} onChange={(layout) => set({ layout })} options={LAYOUTS} />
    </Sheet>
  );
}
