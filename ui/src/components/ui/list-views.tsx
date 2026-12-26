import * as React from "react";
import { Pencil, Plus, Trash2 } from "lucide-react";

import { PromptDialog } from "@/components/PromptDialog";
import { chosenFilters, sameLook, type ListLook, type ListState, type Nouns } from "@/lib/list";
import { toast } from "@/lib/toast";
import type { Action } from "./action-menu";
import { Button } from "./button";
import { ListMenu } from "./list-menu";

/** A search, filters, an order and columns, kept under a name. */
export interface ListView {
  id: string;
  name: string;
  look: ListLook;
}

export interface ListViews {
  /** The ones that come with the list. */
  ready: ListView[];
  /** The reader's own. Left out where they cannot be kept. */
  own?: ListView[];
  /** The ones other people share with the reader, under who shares them. */
  shared?: { label: string; views: ListView[] }[];
  /** Asks for what a new view needs with a form of the page's own, in place of a name alone. */
  onAsk?: () => void;
  /** After saving one: where all of them are. */
  more?: Action[];
  onSave?: (name: string, look: ListLook) => void | Promise<void>;
  onRename?: (id: string, name: string) => void | Promise<void>;
  onUpdate?: (id: string, look: ListLook) => void | Promise<void>;
  onDelete?: (id: string) => void | Promise<void>;
  onRestore?: (view: ListView) => void | Promise<void>;
}

const lookOf = ({ q, filters, sort, flipped }: ListLook): ListLook => ({ q, filters, sort, flipped });

export const openView = (state: ListState, view: ListView | null): ListState => ({
  ...state,
  ...(view ? lookOf(view.look) : { q: "", filters: {}, sort: null, flipped: [] }),
  view: view?.id ?? null,
  page: 1,
});

const everyView = (views?: ListViews) => [...(views?.ready ?? []), ...(views?.own ?? []), ...(views?.shared ?? []).flatMap((s) => s.views)];

export function findView(views: ListViews | undefined, state: ListState): { view: ListView | null; changed: boolean } {
  const view = everyView(views).find((v) => v.id === state.view) ?? null;
  return { view, changed: view !== null && !sameLook(view.look, state) };
}

const nothingChosen = (state: ListState) => state.q.trim() === "" && chosenFilters(state) === 0 && state.sort === null && state.flipped.length === 0;

type Naming = { kind: "new" } | { kind: "rename"; view: ListView } | null;

interface MenuProps {
  views: ListViews;
  state: ListState;
  onState: (state: ListState) => void;
}

/** What can be done with views, besides opening one. Only what the page can keep is offered. */
function viewActions({ views, state, onState }: MenuProps, name: (naming: Naming) => void) {
  const mine = views.own?.find((v) => v.id === state.view);
  const remove = (view: ListView) => {
    void views.onDelete?.(view.id);
    onState({ ...state, view: null });
    toast({ text: `View “${view.name}” deleted. The list stays as it is.`, undo: views.onRestore && (() => void views.onRestore?.(view)) });
  };
  const change: Action[] = mine && views.onRename ? [{ id: "rename", label: "Rename this view…", icon: Pencil, onSelect: () => name({ kind: "rename", view: mine }) }] : [];
  const save: Action[] = views.onSave || views.onAsk ? [{ id: "save", label: "Save this list as a view…", icon: Plus, reason: nothingChosen(state) ? "Search, filter or sort first" : undefined, onSelect: () => (views.onAsk ? views.onAsk() : name({ kind: "new" })) }] : [];
  const drop: Action[] = mine && views.onDelete ? [{ id: "delete", label: "Delete this view", icon: Trash2, onSelect: () => remove(mine) }] : [];
  return { groups: [[...change, ...save], views.more ?? []], destructive: drop };
}

const options = (list: ListView[]) => list.map((v) => ({ value: v.id, label: v.name }));

/** The views of a list, and the ways to keep one of one's own. */
export function ViewsMenu({ nouns, says, ...menu }: MenuProps & {
  nouns: Nouns;
  /** What the list is narrowed to now, in words. */
  says: string;
}) {
  const [naming, setNaming] = React.useState<Naming>(null);
  const { views, state, onState } = menu;
  const own = views.own ?? [];
  const every = everyView(views);
  return (
    <>
      <ListMenu
        label="Views"
        choices={{
          value: state.view ?? "",
          onChange: (id) => onState(openView(state, every.find((v) => v.id === id) ?? null)),
          sections: [{ options: [{ value: "", label: `All ${nouns[1]}` }, ...options(views.ready)] }, { label: "Saved by you", options: options(own) }, ...(views.shared ?? []).map((s) => ({ label: s.label, options: options(s.views) }))],
        }}
        {...viewActions(menu, setNaming)}
      />
      <NameView naming={naming} own={own} says={says} onClose={() => setNaming(null)} onName={(name) => (naming?.kind === "rename" ? views.onRename?.(naming.view.id, name) : views.onSave?.(name, lookOf(state)))} />
    </>
  );
}

function NameView({ naming, own, says, onClose, onName }: { naming: Naming; own: ListView[]; says: string; onClose: () => void; onName: (name: string) => void | Promise<void> }) {
  const renamed = naming?.kind === "rename" ? naming.view : null;
  const taken = (name: string) => own.some((v) => v.id !== renamed?.id && v.name.toLowerCase() === name.trim().toLowerCase());
  return (
    <PromptDialog
      open={naming !== null}
      onOpenChange={(open) => { if (!open) onClose(); }}
      title={renamed ? "Rename this view" : "Save this list as a view"}
      fields={[{
        name: "name",
        label: "Name",
        help: "Only you see it. A view saves the search, filters, sort order and columns.",
        defaultValue: renamed?.name,
        required: true,
        max: 80,
        check: (name) => (taken(name) ? "You already have a view by that name. Type another one." : ""),
      }]}
      confirmLabel={renamed ? "Rename" : "Save view"}
      onConfirm={async ({ name = "" }) => {
        await onName(name.trim());
        onClose();
      }}
    >
      {!renamed && says && <p className="text-muted-foreground">{says}</p>}
    </PromptDialog>
  );
}

/** What can be done once a view no longer shows what it was saved with. */
export function ViewChanged({ views, view, state, onState }: { views: ListViews; view: ListView; state: ListState; onState: (state: ListState) => void }) {
  const mine = views.own?.some((v) => v.id === view.id);
  return (
    <>
      <Button type="button" variant="link" onClick={() => onState(openView(state, view))}>Back to the saved view</Button>
      {mine && views.onUpdate && <Button type="button" variant="link" onClick={() => void views.onUpdate?.(view.id, lookOf(state))}>Save the change</Button>}
    </>
  );
}
