import { useState, type ReactNode } from "react";
import { Maximize2 } from "lucide-react";

import { ExpandedView } from "@/components/ui/expanded-view";
import type { useExpandedView } from "@/components/assetviewer/useExpandedView";
import { DocActionsContext, type DocAction } from "@/components/renderers/docActions";
import { IconButton } from "@/components/ui/button";
import { ViewerIn } from "@/components/ui/viewer";
import { useIsMobile } from "@/hooks/useIsMobile";

interface Props {
  name: string;
  /** "Web page, 214 bytes" */
  what: ReactNode;
  /** The one button for its text: "Edit HTML". */
  tool?: ReactNode;
  full: ReturnType<typeof useExpandedView>;
  /** The page's own buttons, such as Present, for the menu of a phone. */
  onDocActions: (actions: DocAction[]) => void;
  /** Draws it, with the place where its own buttons go. */
  children: (slot: HTMLElement | null) => ReactNode;
}

/** The thing itself in its frame, which also fills the screen on asking. */
export function ContentCard({ name, what, tool, full, onDocActions, children }: Props) {
  const [slot, setSlot] = useState<HTMLElement | null>(null);
  const phone = useIsMobile();
  return (
    <section aria-label="Content" className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-lg border bg-card">
      <div className="flex shrink-0 flex-wrap items-center gap-2 border-b px-3 py-1.5">
        <span className="min-w-0 flex-1 truncate text-muted-foreground">{what}</span>
        <span ref={setSlot} data-testid="content-controls" className="flex flex-wrap items-center gap-2 empty:hidden" />
        {tool}
        <IconButton label="Full screen" onClick={full.expand}><Maximize2 aria-hidden /></IconButton>
      </div>
      <DocActionsContext.Provider value={phone ? onDocActions : null}>
        <ExpandedView expanded={full.expanded} title={name} onClose={full.close}>
          {/* A web page with nothing to press in it is scrolled with the keys from here. On a phone the page is as long as the file: data-grows says so to a viewer that has to stay lower. */}
          <div role="group" aria-label={name} tabIndex={0} data-grows={phone && !full.expanded} className="flex min-h-0 flex-1 flex-col overflow-auto outline-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring [&_iframe]:rounded-none [&_iframe]:border-0">
            <ViewerIn fill download="place">{children(slot)}</ViewerIn>
          </div>
        </ExpandedView>
      </DocActionsContext.Provider>
    </section>
  );
}
