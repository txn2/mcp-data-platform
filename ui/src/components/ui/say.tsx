import * as React from "react";
import { ChevronRight, Check, Clock, Copy, Info, TriangleAlert, type LucideIcon } from "lucide-react";

import { useCopy } from "@/lib/useCopy";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { Skeleton } from "./skeleton";

export interface SayProps {
  icon?: LucideIcon;
  /** What is so. */
  title: React.ReactNode;
  /** What it means for the reader. */
  children?: React.ReactNode;
  /** What still works. */
  still?: React.ReactNode;
  /** What to do, as buttons. */
  actions?: React.ReactNode;
  /** Anything longer: details for support, a field to write in. */
  more?: React.ReactNode;
  /** Something went wrong, so it is read out at once. */
  error?: boolean;
  /** Above content that is still useful, or inside one part of a page. */
  small?: boolean;
  className?: string;
}

const TITLE = { true: "font-semibold", false: "text-base font-semibold" };
const SIGN = { true: "size-4.5", false: "size-6.5" };

/** What a page says when there is nothing to show, or something went wrong. */
export function Say({ icon: Icon, title, children, still, actions, more, error = false, small = false, className }: SayProps) {
  return (
    <div data-slot="say" role={error ? "alert" : "status"} className={cn("flex max-w-155 items-start gap-3.5", small ? "gap-2.5 py-2.5" : "py-5.5", className)}>
      {Icon && <Icon aria-hidden className={cn("mt-0.5 shrink-0", SIGN[`${small}`], error ? "text-destructive" : "text-muted-foreground")} />}
      <div className="min-w-0 flex-1 wrap-anywhere">
        <div className={TITLE[`${small}`]}>{title}</div>
        {children && <div className="mt-1 max-w-[60ch] text-soft-foreground">{children}</div>}
        {still && <div className="mt-1 text-muted-foreground">{still}</div>}
        {actions && <div className="mt-3 flex flex-wrap items-center gap-2">{actions}</div>}
        {more}
      </div>
    </div>
  );
}

/** "This could not be loaded", with how often it was tried and a way to try again. */
export function NotLoaded({ what, still, onRetry, tries = 1, details, small, className }: {
  /** "Your automations" */
  what: string;
  still?: React.ReactNode;
  onRetry?: () => void;
  tries?: number;
  details?: string;
  small?: boolean;
  className?: string;
}) {
  return (
    <Say
      error
      small={small}
      className={className}
      icon={TriangleAlert}
      title={`${what} could not be loaded${tries > 1 ? ", again" : ""}`}
      still={still}
      actions={onRetry && <Button type="button" onClick={onRetry}>Try again</Button>}
      more={details && <SupportDetails text={details} />}
    >
      {tries > 1 ? `Tried ${tries === 2 ? "twice" : `${tries} times`}. Wait a few minutes before trying again.` : "Try again in a moment."}
    </Say>
  );
}

/** What an administrator may ask for, one press away and never in the way. */
export function SupportDetails({ text }: { text: string }) {
  const { copied, copy } = useCopy();
  const box = React.useRef<HTMLPreElement>(null);
  React.useEffect(() => {
    if (copied === "no" && box.current) getSelection()?.selectAllChildren(box.current);
  }, [copied]);
  return (
    <details className="group mt-3.5">
      <summary className="inline-flex min-h-control cursor-pointer list-none items-center gap-1 rounded-sm text-soft-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">
        <ChevronRight aria-hidden className="size-4 transition-transform group-open:rotate-90" />Details for support
      </summary>
      <div className="mt-1.5 grid grid-cols-[minmax(0,1fr)] justify-items-start gap-2">
        <pre ref={box} tabIndex={0} aria-label="Details for support" className="w-full rounded-sm border bg-muted px-3 py-2.5 font-mono text-code whitespace-pre-wrap wrap-anywhere">{text}</pre>
        <Button type="button" variant="outline" onClick={() => copy(text)}>{copied === "yes" ? <><Check />Copied</> : <><Copy />Copy</>}</Button>
        <span role="status" className={cn("text-muted-foreground", copied !== "no" && "sr-only")}>{copied === "no" && "The text could not be copied automatically. It is selected, so you can copy it manually."}{copied === "yes" && "Copied"}</span>
      </div>
    </details>
  );
}

const SLOW_AFTER = 4_000;
const STUCK_AFTER = 15_000;

/**
 * Loading: the shape of what comes, then words when it takes longer than it
 * should.
 */
export function Loading({ children, usual = "You can keep waiting or try again.", onRestart, label = "Loading", className }: {
  /** The shape of what comes. Rows of a list, unless given. */
  children?: React.ReactNode;
  usual?: string;
  onRestart?: () => void;
  label?: string;
  className?: string;
}) {
  const [slow, setSlow] = React.useState<0 | 1 | 2>(0);
  React.useEffect(() => {
    const timers = [setTimeout(() => setSlow(1), SLOW_AFTER), setTimeout(() => setSlow(2), STUCK_AFTER)];
    return () => timers.forEach(clearTimeout);
  }, []);
  return (
    <div role="status" className={className}>
      <span className="sr-only">{label}</span>
      {/* It appears a moment later, so that a quick answer does not flash. */}
      <div aria-hidden className="animate-in fade-in duration-1 fill-mode-both delay-150">{children ?? <LoadingRows />}</div>
      {/* Under the shape, so that nothing moves when it is said. */}
      {slow > 0 && (
        <div className="flex flex-wrap items-center gap-2 py-3 text-soft-foreground">
          <Clock className="size-4 shrink-0" aria-hidden />
          <span className="min-w-0 flex-1">{slow === 2 ? <><b>This is taking longer than expected.</b> {usual}</> : "Still loading…"}</span>
          {slow === 2 && onRestart && <Button type="button" variant="outline" onClick={onRestart}>Try again</Button>}
        </div>
      )}
    </div>
  );
}

const WIDTHS = [["w-[44%]", "w-[70%]"], ["w-[32%]", "w-[58%]"], ["w-[38%]", "w-[64%]"], ["w-[27%]", "w-1/2"]] as const;

/** The shape of a list's rows. */
export function LoadingRows({ rows = 5 }: { rows?: number }) {
  return (
    <div className="grid">
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="grid gap-2 border-b py-3.5 last:border-b-0">
          <Skeleton className={cn("h-2.5", WIDTHS[i % 4]![0])} />
          <Skeleton className={cn("h-2.5", WIDTHS[i % 4]![1])} />
        </div>
      ))}
    </div>
  );
}

/** What just happened, said beside the button that did it. */
export function Result({ children, ok = true }: { children?: React.ReactNode; ok?: boolean }) {
  return (
    <span role="status" className={cn("inline-flex min-w-0 items-center gap-1.25 wrap-anywhere", ok ? "text-ok" : "text-soft-foreground")}>
      {children && <>{ok && <Check className="size-3.5 shrink-0" aria-hidden />}{children}</>}
    </span>
  );
}

const NOTES = { plain: "bg-muted", info: "bg-selected", warn: "bg-warn-surface", error: "bg-error-surface" };

/** A note where it matters: beside a field, above a button, over a list. */
export function Note({ tone = "plain", title, children, className }: { tone?: keyof typeof NOTES; title?: React.ReactNode; children?: React.ReactNode; className?: string }) {
  const Icon = tone === "info" ? Info : TriangleAlert;
  return (
    <div role={tone === "error" ? "alert" : undefined} className={cn("flex min-w-0 gap-2.5 rounded-md px-3 py-2.5", NOTES[tone], className)}>
      {tone !== "plain" && <Icon aria-hidden className={cn("mt-0.5 size-4 shrink-0", tone === "warn" && "text-warn", tone === "error" && "text-destructive")} />}
      <div className="min-w-0 flex-1 wrap-anywhere">
        {title && <div className="font-semibold">{title}</div>}
        {children}
      </div>
    </div>
  );
}
