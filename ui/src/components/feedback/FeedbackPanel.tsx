import { useMemo, useState, type ComponentProps } from "react";
import { Plus } from "lucide-react";
import { useDirectoryNames, useInfiniteThreads } from "@/api/portal/hooks";
import type { FeedbackTarget, ThreadWithMeta } from "@/api/portal/types";
import { InfiniteFooter } from "@/components/InfiniteFooter";
import type { PanelSheetState } from "@/components/layout/PageArea";
import { Button } from "@/components/ui/button";
import { NotLoaded } from "@/components/ui/say";
import { readFailed } from "@/lib/readFailed";
import { cn } from "@/lib/utils";
import { useDraftGuard } from "./draftGuard";
import { GeneralFeedbackNotice } from "./GeneralFeedbackNotice";
import { isClosed } from "./meta";
import { NewThreadForm } from "./NewThreadForm";
import { SheetHandle } from "./SheetControls";
import { SignoffNote, signoffTargetOf } from "./SignoffBadge";
import { filterForTarget } from "./targetFilter";
import { ThreadDetail } from "./ThreadDetail";
import { ThreadHead, type PanelFrame } from "./ThreadHead";
import { FIRST_VIEW, ThreadList, useViewFocus, type ListView } from "./ThreadList";
import { MARK_STYLE, useMarks, type Mark } from "./useMarks";
import { useTextQuoteAnchor } from "./useTextQuoteAnchor";

interface Props {
  target: FeedbackTarget;
  canModerate: boolean;
  /** Left out where the panel is a page of its own. */
  onClose?: () => void;
  /** Part of a page that scrolls, rather than a column with its own scrolling (#1798). */
  flow?: boolean;
  /** Set while the panel is a sheet under the item on a narrow screen (#2705). */
  sheet?: PanelSheetState | null;
  /** The thread a notification's link names (#2906). */
  initialThreadId?: string | null;
  /** Why nothing can be added or changed here. The threads are still read (#3575). */
  readOnly?: string;
}

type View = { kind: "list" } | { kind: "new" } | { kind: "thread"; id: string };

const keyOf = (view: View) => (view.kind === "thread" ? view.id : view.kind);

/** Where the cursor goes back to on the list: the thread that was read, or what started a new one. */
function cameFrom(before: View, now: View): string | null {
  if (now.kind === "new") return "textarea";
  if (now.kind !== "list") return null;
  return before.kind === "thread" ? `[data-thread="${CSS.escape(before.id)}"]` : "[data-add]";
}

/** The passages open threads are about, each once. */
function marksOf(threads: ThreadWithMeta[]): Mark[] {
  const marks = new Map<string, Mark>();
  for (const t of threads) {
    if (t.anchor?.type !== "text_quote" || isClosed(t.status)) continue;
    const mark = marks.get(t.anchor.exact);
    if (mark) mark.ids.push(t.id);
    else marks.set(t.anchor.exact, { quote: t.anchor, ids: [t.id] });
  }
  return [...marks.values()];
}

/** Which view is shown, and where the cursor goes when it changes. */
function useViews(first: View) {
  const [{ view, from }, setAt] = useState<{ view: View; from: string | null }>({ view: first, from: null });
  const go = (next: View) => setAt((was) => ({ view: next, from: cameFrom(was.view, next) }));
  return {
    view,
    root: useViewFocus(keyOf(view), from),
    toList: () => go({ kind: "list" }),
    toThread: (id: string) => go({ kind: "thread", id }),
    toNew: () => go({ kind: "new" }),
  };
}

/** What people say about one item: the list, one conversation, or writing a new one. */
export function FeedbackPanel({ target, canModerate, onClose, flow, sheet, initialThreadId, readOnly }: Props) {
  const list = useInfiniteThreads(filterForTarget(target));
  const { availableAnchor } = useTextQuoteAnchor();
  const { view, root, toList, toThread, toNew } = useViews(initialThreadId ? { kind: "thread", id: initialThreadId } : { kind: "list" });
  const [listView, setListView] = useState<ListView>(FIRST_VIEW);
  const drafts = useDraftGuard();
  const marks = useMemo(() => marksOf(list.data?.data ?? []), [list.data]);
  useMarks(marks, keyOf(view), (ids) => drafts.leave(() => {
    if (ids.length === 1) return toThread(ids[0]!);
    setListView({ ...FIRST_VIEW, only: ids });
    toList();
  }));

  const frame = { sheet, onClose };
  return drafts.guard(
    <div ref={root} className={cn("flex w-full flex-col bg-card", !flow && "h-full")} data-testid="feedback-panel">
      <style>{MARK_STYLE}</style>
      {sheet && <SheetHandle sheet={sheet} />}
      {view.kind === "list" && (
        <ListPage list={list} target={target} owner={canModerate} view={listView} onView={setListView} onSelect={toThread} onAdd={readOnly ? undefined : toNew} flow={flow} frame={frame} readOnly={readOnly} />
      )}
      {view.kind === "new" && <NewThread target={target} availableAnchor={availableAnchor} {...frame} onCancel={toList} onCreated={toThread} />}
      {view.kind === "thread" && (
        <>
          <ReadOnlyNote text={readOnly} />
          <div className="min-h-0 flex-1">
            <ThreadDetail threadId={view.id} canModerate={canModerate} readOnly={!!readOnly} onBack={toList} onDeleted={toList} {...frame} />
          </div>
        </>
      )}
    </div>,
  );
}

interface ListProps {
  list: ReturnType<typeof useInfiniteThreads>;
  target: FeedbackTarget;
  owner: boolean;
  view: ListView;
  onView: (view: ListView) => void;
  onSelect: (threadId: string) => void;
  onAdd?: () => void;
}

function ListPage({ flow, frame, readOnly, ...list }: ListProps & { flow?: boolean; frame: PanelFrame; readOnly?: string }) {
  const { onAdd } = list;
  // With nothing there yet, the list itself offers to add the first.
  const some = Boolean(list.list.data?.data.length);
  return (
    <>
      <ThreadHead title="Feedback" {...frame}>{onAdd && some && <Button type="button" data-add onClick={onAdd}><Plus aria-hidden />Add</Button>}</ThreadHead>
      <ReadOnlyNote text={readOnly} />
      <div className={cn(!flow && "min-h-0 flex-1 overflow-auto")} data-testid="feedback-panel-body"><List {...list} /></div>
    </>
  );
}

function NewThread(props: ComponentProps<typeof NewThreadForm>) {
  return (
    <>
      {props.target.type === "standalone" && <div className="border-b px-4 py-2"><GeneralFeedbackNotice /></div>}
      <div className="min-h-0 flex-1"><NewThreadForm {...props} /></div>
    </>
  );
}

function ReadOnlyNote({ text }: { text?: string }) {
  return text ? <p className="border-b bg-muted px-4 py-2 text-xs text-muted-foreground">{text}</p> : null;
}

/** The threads read so far, or that they could not be read. */
function List({ list, target, owner, view, onView, onSelect, onAdd }: ListProps) {
  const threads = list.data?.data ?? [];
  const signoff = signoffTargetOf(target.type, target.type === "standalone" ? undefined : target.id);
  const against = threads.find((t) => t.kind === "rejection" && !isClosed(t.status))?.author_email;
  const names = useDirectoryNames(against ? [against] : []);
  if (readFailed(list)) return <div className="px-4 py-2"><NotLoaded small what="The feedback" onRetry={() => void list.refetch()} /></div>;
  return (
    <>
      {signoff && <div className="px-3 pt-3 empty:hidden md:px-4"><SignoffNote {...signoff} against={against && (names[against.toLowerCase()] ?? against)} /></div>}
      <ThreadList threads={threads} isLoading={list.isLoading} owner={owner} hasMore={list.hasNextPage} view={view} onView={onView} onSelect={onSelect} onAdd={onAdd} />
      <div className="p-3 empty:hidden">
        <InfiniteFooter hasMore={list.hasNextPage} isLoadingMore={list.isFetchingNextPage} onLoadMore={list.fetchNextPage} />
      </div>
    </>
  );
}
