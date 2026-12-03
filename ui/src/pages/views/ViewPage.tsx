import { useState } from "react";
import { ChevronLeft, MoreHorizontal } from "lucide-react";
import { ApiError } from "@/api/portal/client";
import { useCollection } from "@/api/portal/hooks/collections";
import {
  useCreateView,
  useUpdateView,
  useView,
  useViewRun,
  useViewShares,
  type SavedView,
  type ViewLayout,
  type ViewRun,
} from "@/api/portal/hooks/views";
import { RecordOpen } from "@/components/library/RecordOpen";
import { StarButton } from "@/components/library/StarButton";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useIsMobile } from "@/hooks/useIsMobile";
import { AssetGrid } from "@/pages/assets/browse/AssetGrid";
import { useResolvedDark } from "@/stores/theme";
import { ViewBoard } from "./ViewBoard";
import { DeleteViewDialog, RenameViewDialog } from "./ViewDialogs";
import { Segmented, ViewFormDialog } from "./ViewFormDialog";
import { ViewShareDialog } from "./ViewShareDialog";
import { ViewTable } from "./ViewTable";
import { audienceOf, filterChips, permissionWord, sortLabel } from "./viewText";

// ViewPage opens one saved view (#2505): its filters as chips, the count of
// what this person can open, and the assets in the layout the view saved. The
// layout control here changes the view for everyone who may edit it; a viewer
// share's recipient switches it for this visit only.

type Dialog = "edit" | "share" | "rename" | "delete" | "duplicate" | null;

const LAYOUT_OPTIONS: { value: ViewLayout; label: string }[] = [
  { value: "grid", label: "Grid" },
  { value: "table", label: "Table" },
  { value: "board_status", label: "Board by status" },
  { value: "board_tag", label: "Board by tag" },
];

export function ViewPage({ viewId, onNavigate }: { viewId: string; onNavigate: (path: string) => void }) {
  const view = useView(viewId);
  const [localLayout, setLocalLayout] = useState<ViewLayout | null>(null);
  const layout = localLayout ?? view.data?.layout ?? "grid";
  const run = useViewRun(viewId, layout.startsWith("board") ? 200 : 100);
  const update = useUpdateView();
  const [dialog, setDialog] = useState<Dialog>(null);

  if (view.isError) {
    if (view.error instanceof ApiError && view.error.status === 404) return <ViewNotFound onNavigate={onNavigate} />;
    return <Failure text="This view could not be loaded." onRetry={() => void view.refetch()} />;
  }
  if (!view.data) return <p className="py-12 text-center text-sm text-muted-foreground">Loading...</p>;
  const v = view.data;
  const canEdit = v.permission !== "viewer";

  function changeLayout(next: ViewLayout) {
    setLocalLayout(next);
    if (canEdit) update.mutate({ id: v.id, layout: next }, { onSuccess: () => setLocalLayout(null) });
  }

  return (
    <div className="space-y-4" data-testid="view-page">
      <RecordOpen kind="view" id={v.id} />
      <Header view={v} layout={layout} onLayout={changeLayout} onDialog={setDialog} onNavigate={onNavigate} />
      <Filters view={v} />
      <Results run={run} layout={layout} onNavigate={onNavigate} />
      <ViewDialogs view={v} dialog={dialog} setDialog={setDialog} onNavigate={onNavigate} />
    </div>
  );
}

function Header({
  view,
  layout,
  onLayout,
  onDialog,
  onNavigate,
}: {
  view: SavedView;
  layout: ViewLayout;
  onLayout: (l: ViewLayout) => void;
  onDialog: (d: Dialog) => void;
  onNavigate: (path: string) => void;
}) {
  const phone = useIsMobile();
  const canEdit = view.permission !== "viewer";
  const isOwner = view.permission === "owner";
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 space-y-1">
          <button type="button" className="flex items-center gap-1 text-xs text-muted-foreground hover:underline" onClick={() => onNavigate("/views")}>
            <ChevronLeft className="size-3" />
            Views
          </button>
          <h1 className="text-xl font-semibold">{view.name}</h1>
          {view.description && <p className="text-sm text-muted-foreground">{view.description}</p>}
          <Whose view={view} />
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <StarButton kind="view" id={view.id} variant="icon" />
          {!phone && <Segmented label="Layout" options={LAYOUT_OPTIONS} value={layout} onChange={onLayout} />}
          {!phone && (
            <Button variant="outline" size="sm" onClick={() => onDialog("edit")}>
              {canEdit ? "Edit filters" : "Filters"}
            </Button>
          )}
          {!phone && isOwner && (
            <Button variant="outline" size="sm" onClick={() => onDialog("share")}>Share</Button>
          )}
          <MoreMenu view={view} phone={phone} layout={layout} onLayout={onLayout} onDialog={onDialog} />
        </div>
      </div>
    </div>
  );
}

/** Whose the view is and who it reaches, as the header's second line says. */
function Whose({ view }: { view: SavedView }) {
  const isOwner = view.permission === "owner";
  const shares = useViewShares(view.id, isOwner);
  if (!isOwner) {
    return (
      <p className="text-xs text-muted-foreground">
        {view.owner_email}&rsquo;s view · you {permissionWord(view.permission)}
      </p>
    );
  }
  const list = shares.data ?? [];
  const reach = list.length === 0 ? "only you" : `shared with ${list.map((s) => `${audienceOf(s)}, ${permissionWord(s.permission)}`).join("; ")}`;
  return <p className="text-xs text-muted-foreground">Yours · {reach}</p>;
}

function MoreMenu({
  view,
  phone,
  layout,
  onLayout,
  onDialog,
}: {
  view: SavedView;
  phone: boolean;
  layout: ViewLayout;
  onLayout: (l: ViewLayout) => void;
  onDialog: (d: Dialog) => void;
}) {
  const canEdit = view.permission !== "viewer";
  const isOwner = view.permission === "owner";
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" aria-label="More">
          <MoreHorizontal />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {phone && (
          <>
            {LAYOUT_OPTIONS.map((o) => (
              <DropdownMenuItem key={o.value} onSelect={() => onLayout(o.value)}>
                Layout: {o.label}
                {layout === o.value ? " ✓" : ""}
              </DropdownMenuItem>
            ))}
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => onDialog("edit")}>{canEdit ? "Edit filters" : "Filters"}</DropdownMenuItem>
            {isOwner && <DropdownMenuItem onSelect={() => onDialog("share")}>Share</DropdownMenuItem>}
            <DropdownMenuSeparator />
          </>
        )}
        {canEdit && <DropdownMenuItem onSelect={() => onDialog("rename")}>Rename</DropdownMenuItem>}
        <DropdownMenuItem onSelect={() => onDialog("duplicate")}>Duplicate</DropdownMenuItem>
        {isOwner && (
          <DropdownMenuItem className="text-destructive" onSelect={() => onDialog("delete")}>
            Delete view
          </DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function Filters({ view }: { view: SavedView }) {
  const chips = [...filterChips(view.filters), `Sort: ${sortLabel(view.sort)}`];
  const collectionId = view.filters.collection_id ?? "";
  const collection = useCollection(collectionId);
  const hidden = !!collectionId && collection.isError;
  return (
    <div className="space-y-2">
      <ul className="flex flex-wrap gap-1.5" aria-label="Filters">
        {(!view.filters.scope || view.filters.scope === "all") && <li className="rounded-full border px-2.5 py-0.5 text-xs">Everything I can open</li>}
        {collectionId && (
          <li className="rounded-full border px-2.5 py-0.5 text-xs">
            Collection: {hidden ? "a collection you cannot open" : (collection.data?.name ?? "…")}
          </li>
        )}
        {chips.map((c) => (
          <li key={c} className="rounded-full border px-2.5 py-0.5 text-xs">{c}</li>
        ))}
      </ul>
      {hidden && (
        <p className="rounded-md border border-amber-300/60 bg-amber-50 px-3 py-2 text-sm text-amber-900 dark:border-amber-800 dark:bg-amber-950 dark:text-amber-100" data-testid="hidden-collection">
          This view filters on a collection you cannot open, so it shows nothing from it. Ask the view&rsquo;s owner if you expected results.
        </p>
      )}
    </div>
  );
}

function Results({ run, layout, onNavigate }: { run: ReturnType<typeof useViewRun>; layout: ViewLayout; onNavigate: (path: string) => void }) {
  const isDark = useResolvedDark();
  if (run.isError) return <Failure text="This view could not be run." onRetry={() => void run.refetch()} />;
  if (!run.data) return <ResultsSkeleton />;
  const r: ViewRun = run.data;
  if (r.total === 0) {
    return (
      <div className="rounded-lg border border-dashed px-4 py-10 text-center" data-testid="view-empty">
        <p className="font-medium">No assets you can open match this view</p>
        <p className="text-sm text-muted-foreground">Assets you cannot open are never listed or counted here.</p>
      </div>
    );
  }
  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground" data-testid="view-count">
        {r.total} {r.total === 1 ? "asset" : "assets"} you can open. Someone else opening this view may see a different number: each person sees only what they can already open.
      </p>
      {layout === "table" && <ViewTable assets={r.data} onNavigate={onNavigate} />}
      {layout === "grid" && (
        <AssetGrid
          items={r.data.map((asset) => ({
            asset,
            share: r.permissions?.[asset.id] ? { shared_by: asset.owner_email, permission: r.permissions[asset.id]! } : undefined,
          }))}
          shareSummaries={r.share_summaries}
          isDark={isDark}
          dateKey="updated_at"
          onNavigate={onNavigate}
        />
      )}
      {layout === "board_status" && <ViewBoard run={r} by="status" onNavigate={onNavigate} />}
      {layout === "board_tag" && <ViewBoard run={r} by="tag" onNavigate={onNavigate} />}
      {r.data.length < r.total && (
        <p className="text-center text-xs text-muted-foreground">
          Showing {r.data.length} of {r.total}.
        </p>
      )}
    </div>
  );
}

function ResultsSkeleton() {
  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-3" aria-label="Loading">
      {[0, 1, 2].map((i) => (
        <div key={i} className="h-40 animate-pulse rounded-lg bg-muted" />
      ))}
    </div>
  );
}

export function Failure({ text, onRetry }: { text: string; onRetry: () => void }) {
  return (
    <div role="alert" className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-destructive/40 bg-destructive/5 px-4 py-3 text-sm">
      <span>{text}</span>
      <Button variant="outline" size="sm" onClick={onRetry}>Try again</Button>
    </div>
  );
}

function ViewNotFound({ onNavigate }: { onNavigate: (path: string) => void }) {
  return (
    <div className="mx-auto max-w-md space-y-3 py-16 text-center" data-testid="view-not-found">
      <h1 className="text-lg font-semibold">View not found</h1>
      <p className="text-sm text-muted-foreground">It may have been deleted, the link may be wrong, or it is not shared with you.</p>
      <Button variant="outline" onClick={() => onNavigate("/views")}>Back to Views</Button>
    </div>
  );
}

function ViewDialogs({
  view,
  dialog,
  setDialog,
  onNavigate,
}: {
  view: SavedView;
  dialog: Dialog;
  setDialog: (d: Dialog) => void;
  onNavigate: (path: string) => void;
}) {
  const update = useUpdateView();
  const create = useCreateView();
  const shares = useViewShares(view.id, view.permission === "owner");
  const close = () => setDialog(null);
  const sharedNote = sharedEditNote(view, shares.data?.length ?? 0);
  const duplicate = () => setDialog("duplicate");
  switch (dialog) {
    case "edit":
      return view.permission === "viewer" ? (
        <ViewFormDialog key="read" mode="read" title="Filters" view={view} onDuplicate={duplicate} onClose={close} />
      ) : (
        <ViewFormDialog
          key="edit"
          mode="edit"
          title="Edit filters"
          view={view}
          sharedNote={sharedNote}
          onSave={(def) => update.mutateAsync({ id: view.id, filters: def.filters, sort: def.sort, layout: def.layout })}
          onClose={close}
        />
      );
    case "duplicate":
      return (
        <ViewFormDialog
          key="duplicate"
          mode="create"
          title="Duplicate as my view"
          view={{ ...view, name: `${view.name} (copy)` }}
          onSave={async (def) => {
            const created = await create.mutateAsync(def);
            onNavigate(`/views/${created.id}`);
          }}
          onClose={close}
        />
      );
    case "share":
      return <ViewShareDialog view={view} onClose={close} />;
    case "rename":
      return <RenameViewDialog view={view} onClose={close} />;
    case "delete":
      return <DeleteViewDialog view={view} shares={shares.data ?? []} onDeleted={() => onNavigate("/views")} onClose={close} />;
    default:
      return null;
  }
}

/** What Edit filters says when the view reaches other people, "" when it does not. */
function sharedEditNote(view: SavedView, shareCount: number): string {
  if (view.permission === "owner" && shareCount === 0) return "";
  return "This view is shared. Your changes apply for everyone it is shared with.";
}
