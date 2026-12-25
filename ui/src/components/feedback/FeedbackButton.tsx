import { useContext, useLayoutEffect, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { MessageSquare } from "lucide-react";
import { useThreads } from "@/api/portal/hooks";
import type { FeedbackTarget } from "@/api/portal/types";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { BESIDE_THE_PAGE_MIN_WIDTH, ItemPanelSlot, usePanelSheet } from "@/components/layout/PageArea";
import { FeedbackPanel } from "./FeedbackPanel";
import { filterForTarget } from "./targetFilter";
import { useDeckArrowKeys } from "./useDeckArrowKeys";
import { threadInHash } from "./threadHash";
import { usePortalAccess } from "@/hooks/usePortalAccess";

interface Props {
  target: FeedbackTarget;
  // canModerate hints that the caller owns/edits the target, so moderation
  // controls show without a round-trip. The backend still enforces access.
  canModerate?: boolean;
  // compact is the icon form a phone's one-row toolbar takes (#2601): the
  // speech bubble with the open-thread count on it.
  compact?: boolean;
  // readOnly is why the discussion can be read but not joined, shown where the
  // reply box would be: an archived work item (#3575).
  readOnly?: string;
  // words is the form at the end of a text (#3323): "Comment", or how many
  // conversations are open.
  words?: boolean;
  /** Draws the page's own way to open it, such as a line of a menu. It gets nothing where the reader has no Feedback. */
  children?: (open?: () => void) => ReactNode;
}

// FeedbackButton is the single drop-in entry point a viewer mounts in its
// toolbar. It renders a "Feedback (N)" button and, when toggled, the panel
// beside the item, or under it on a narrow screen. State is fully self-contained
// so viewers need no layout changes. Nothing lies over the item while the panel
// is open (#2583): a reviewer keeps reading, scrolling and paging as they write,
// and a text selection in the content (used for anchoring) survives.
//
// A persona without Feedback (#2225) gets no button, and no thread read: the
// threads routes refuse it.
export function FeedbackButton(props: Props) {
  const { feedback } = usePortalAccess();
  if (!feedback) return props.children?.() ?? null;
  return <FeedbackToggle {...props} />;
}

function FeedbackToggle({ target, canModerate = false, compact = false, readOnly, words = false, children }: Props) {
  // A notification's link names the thread it is about (#2906): the panel
  // opens on it, and opening it marks the reader's rows about it read.
  const [linked] = useState(threadInHash);
  const [open, setOpen] = useState(linked !== null);
  const slot = useContext(ItemPanelSlot);
  // The panel is a sheet only where it is placed under the page (#2705).
  const sheet = usePanelSheet();
  useDeckArrowKeys(open);
  useLayoutEffect(() => {
    if (open) bringContentAboveSheet();
  }, [open]);
  const { data } = useThreads(filterForTarget(target));
  const openCount = (data?.data ?? []).filter((t) => t.status === "open").length;

  return (
    <>
      {children ? children(() => setOpen(true)) : <Opener compact={compact} words={words} openCount={openCount} onOpen={() => setOpen(true)} />}

      {open && placePanel(
          <FeedbackPanel
            target={target}
            canModerate={canModerate}
            readOnly={readOnly}
            onClose={() => setOpen(false)}
            sheet={slot ? sheet : null}
            initialThreadId={linked}
          />,
          slot,
        )}
    </>
  );
}

/** What opens the panel, in the form the page asked for. */
function Opener({ compact, words, openCount, onOpen }: { compact: boolean; words: boolean; openCount: number; onOpen: () => void }) {
  if (compact) return <CompactButton openCount={openCount} onOpen={onOpen} />;
  if (words) return <Button type="button" variant="ghost" onClick={onOpen}><MessageSquare aria-hidden />{openCount > 0 ? `Comments ${openCount}` : "Comment"}</Button>;
  return (
    <Button type="button" variant="outline" size="sm" onClick={onOpen} title="Feedback">
      <MessageSquare />
      Feedback
      {openCount > 0 && <Badge className="px-1.5 text-xs">{openCount}</Badge>}
    </Button>
  );
}

/** CompactButton is Feedback as an icon with the open-thread count on it, for
 * a phone's one-row toolbar (#2601). */
function CompactButton({ openCount, onOpen }: { openCount: number; onOpen: () => void }) {
  const label = openCount > 0 ? `Feedback, ${openCount} open ${openCount === 1 ? "thread" : "threads"}` : "Feedback";
  return (
    <Button type="button" variant="outline" size="icon-sm" onClick={onOpen} title="Feedback" aria-label={label} className="relative">
      <MessageSquare />
      {openCount > 0 && (
        <span
          aria-hidden
          className="absolute -top-1.5 -right-1.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-primary px-1 text-xs font-bold text-primary-foreground"
        >
          {openCount}
        </span>
      )}
    </Button>
  );
}

/**
 * On a narrow screen the panel takes the lower part of the screen, and the
 * page's own title and toolbars would fill what is left. This scrolls them away
 * so the item itself is what shows above the panel; a reader further down the
 * page stays where they are.
 */
function bringContentAboveSheet(): void {
  if (window.innerWidth >= BESIDE_THE_PAGE_MIN_WIDTH) return;
  const main = document.querySelector("main");
  const toolbar = document.querySelector('[data-testid="content-controls"]')?.parentElement;
  if (!main || !toolbar) return;
  const hidden = toolbar.getBoundingClientRect().bottom - main.getBoundingClientRect().top;
  if (hidden > 0) main.scrollTop += hidden;
}

/** The panel in the space beside the page when there is one, in place otherwise. */
function placePanel(panel: ReactNode, slot: HTMLElement | null): ReactNode {
  return slot ? createPortal(panel, slot) : panel;
}
