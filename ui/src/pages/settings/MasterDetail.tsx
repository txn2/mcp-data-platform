import { createContext, useContext, useMemo, useState } from "react";
import { ChevronLeft, Plus } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useIsMobile } from "@/hooks/useIsMobile";
import { cn } from "@/lib/utils";

// On a phone the rail and the detail do not fit side by side, so the shell
// shows one at a time (#2463): the list, until a record or the add button is
// tapped, and then the detail under a Back control that returns to the list.
// The rail's rows open the detail through this context, so no panel tracks it.
const PhonePane = createContext<{ open: () => void } | null>(null);

// The master/detail shell the personas and connections panels share: a fixed
// left rail listing the records, a scrolling detail pane, and one "add" button
// pinned to the bottom of the rail. Both panels select the same way and mark
// the selected row the same way, so the shape is written once here.

export function MasterDetail({
  list,
  children,
  backLabel = "Back to the list",
  ownPhoneNav = false,
}: {
  list: React.ReactNode;
  children: React.ReactNode;
  // backLabel names the list the phone's Back control returns to.
  backLabel?: string;
  // ownPhoneNav marks a panel that hides its rail on a phone and navigates
  // with a control of its own in the detail (the settings sections' picker):
  // the shell then shows the detail as it is.
  ownPhoneNav?: boolean;
}) {
  const phone = useIsMobile() && !ownPhoneNav;
  const [detail, setDetail] = useState(false);
  const pane = useMemo(() => ({ open: () => setDetail(true) }), []);
  if (phone && detail) {
    return (
      <div className="flex h-full flex-col overflow-hidden">
        <div className="shrink-0 border-b px-2 py-1.5">
          <Button type="button" variant="ghost" size="sm" onClick={() => setDetail(false)}>
            <ChevronLeft />
            {backLabel}
          </Button>
        </div>
        <div className="min-w-0 flex-1 overflow-auto">{children}</div>
      </div>
    );
  }
  if (phone) {
    return (
      <PhonePane.Provider value={pane}>
        <div className="flex h-full overflow-hidden">{list}</div>
      </PhonePane.Provider>
    );
  }
  return (
    <div className="flex h-full overflow-hidden">
      {list}
      <div className="flex-1 overflow-auto">{children}</div>
    </div>
  );
}

export function DetailList({
  header,
  footer,
  children,
}: {
  // header sits above the records and does not scroll with them: a list's
  // search and filters.
  header?: React.ReactNode;
  footer?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <div className="flex w-full shrink-0 flex-col overflow-hidden bg-muted/10 md:w-56 md:border-r">
      {header && <div className="space-y-2 border-b p-2">{header}</div>}
      <div className="flex-1 overflow-auto">{children}</div>
      {footer && <div className="border-t p-2">{footer}</div>}
    </div>
  );
}

// DetailListItem is one selectable record. The selected row carries a primary
// left edge; every row reserves that edge so selecting one does not shift the
// text of the others.
//
// It stays a raw `button` rather than ui/button: this is a full-bleed,
// multi-line navigation row whose selected state is a left edge, and every
// Button variant would have to be unstyled back down to it.
export function DetailListItem({
  selected,
  onClick,
  children,
}: {
  selected: boolean;
  onClick: () => void;
  children: React.ReactNode;
}) {
  const pane = useContext(PhonePane);
  return (
    <button
      type="button"
      onClick={() => {
        onClick();
        pane?.open();
      }}
      className={cn(
        "flex w-full flex-col border-b border-l-2 px-4 py-3 text-left transition-colors",
        selected
          ? "border-l-primary bg-primary/5"
          : "border-l-transparent hover:bg-muted/50",
      )}
    >
      {children}
    </button>
  );
}

export function DetailListGroupLabel({ children }: { children: React.ReactNode }) {
  return (
    <div className="border-b bg-muted/30 px-4 py-1.5 text-xs font-semibold uppercase tracking-wider text-muted-foreground">
      {children}
    </div>
  );
}

// DetailListEmpty is the rail's own "nothing configured" line. It is not an
// EmptyState: the rail is 224px wide and already sits beside the detail pane
// that carries the real empty message and the action.
export function DetailListEmpty({ children }: { children: React.ReactNode }) {
  return (
    <p className="px-4 py-8 text-center text-xs text-muted-foreground">{children}</p>
  );
}

export function DetailListAddButton({
  active,
  label,
  onClick,
}: {
  // active marks the rail button while the detail pane holds the create form,
  // so the pane and the button that opened it agree.
  active: boolean;
  label: string;
  onClick: () => void;
}) {
  const pane = useContext(PhonePane);
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      onClick={() => {
        onClick();
        pane?.open();
      }}
      className={cn("w-full", active && "bg-primary/10 text-primary hover:bg-primary/10")}
    >
      <Plus />
      {label}
    </Button>
  );
}
