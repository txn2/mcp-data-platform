import * as React from "react";
import * as DialogPrimitive from "@radix-ui/react-dialog";
import { ArrowLeft, Check, X, type LucideIcon } from "lucide-react";

import { useIsMobile } from "@/hooks/useIsMobile";
import { useScrollStop } from "@/hooks/useScrollStop";
import { useOpenedFrom } from "@/lib/openedFrom";
import { placeForToast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { Form } from "./form";

type Kind = "form" | "small" | "side" | "question";

export interface SheetQuestion {
  title: string;
  text?: React.ReactNode;
  /** The button that closes and loses it. */
  leave: string;
  stay: string;
}

export interface SheetProps {
  open: boolean;
  /** Called once closing is settled: a sheet with something typed asks first. */
  onClose: () => void;
  /** What will happen: "New project", not "Details". */
  title: string;
  /** What it is about, when the title does not name it. */
  about?: React.ReactNode;
  /**
   * form: in the middle, for up to about eight fields. small: one or two
   * choices; on a phone it comes from the bottom. side: beside the page, when
   * the page is needed while something in it is changed. question: something
   * to answer before going on. It has no corner button, so it is always
   * answered with one of its own, and on a phone those are one above the other.
   */
  kind?: Kind;
  /** The answer of a question that changes nothing. The cursor starts there, unless there is something to type. */
  safe?: React.RefObject<HTMLElement | null>;
  /**
   * Whether something typed would be lost. Closing then asks. Leave it out
   * when the sheet cannot tell: a press outside is then ignored.
   */
  dirty?: boolean;
  /** Work it started is still going, so it cannot be closed. */
  busy?: boolean;
  question?: SheetQuestion;
  steps?: { names: string[]; at: number; onBack: () => void };
  /** Makes the sheet a form. The footer's submit button sends it, as do Enter and Ctrl+Enter. */
  onSubmit?: () => void;
  /** Buttons, the one that acts last. Always in view. */
  footer?: React.ReactNode;
  /** What went wrong, above the buttons. The sheet stays open with everything in it. */
  failure?: React.ReactNode;
  /** Where the cursor starts. Editing on a phone starts at the title, so the keyboard does not cover what is there. */
  startAt?: "field" | "title";
  /** For what is read or compared, not filled in. */
  wide?: boolean;
  /** What is in it is one thing, such as a document: it takes the whole of the sheet, without room around it, and scrolls by itself. */
  fills?: boolean;
  /** Dims the page and takes it out of use. Every kind but `side` always does. */
  modal?: boolean;
  /** What kind of thing it shows, before the title. */
  icon?: LucideIcon;
  className?: string;
  children: React.ReactNode;
}

const LOSE: SheetQuestion = { title: "Close without saving?", text: "Your text will be lost.", leave: "Close without saving", stay: "Keep editing" };

const PANEL = "z-50 flex flex-col bg-card text-foreground shadow-lg outline-none";
const MIDDLE = "max-h-[calc(100dvh-3.5rem)] w-full rounded-md border";
const FROM_BELOW = "max-md:mt-auto max-md:max-h-[92dvh] max-md:max-w-none max-md:rounded-b-none max-md:rounded-t-xl";
const ASKS = "max-w-110 md:my-auto";
const FILLS_PHONE = "max-md:h-dvh max-md:max-h-none max-md:max-w-none max-md:rounded-none max-md:border-0";

function panelClass(kind: Kind, wide: boolean) {
  if (kind === "side") return cn(PANEL, "fixed inset-y-0 right-0 w-full border-l md:w-[min(27.5rem,46vw)]", wide && "md:w-[min(35rem,60vw)]");
  if (kind === "small" || kind === "question") return cn(PANEL, MIDDLE, ASKS, FROM_BELOW);
  return cn(PANEL, MIDDLE, wide ? "max-w-240" : "max-w-140", FILLS_PHONE);
}

const FIELDS = "input:not([type=hidden]):not(:disabled), textarea:not(:disabled), select:not(:disabled), [role=combobox]:not(:disabled), [role=radio][tabindex='0'], [role=switch]:not(:disabled), [role=checkbox]:not(:disabled)";

/** Settles closing: refused while busy, asked about when something typed would be lost. */
function useLeaving({ dirty, busy, onClose }: Pick<SheetProps, "dirty" | "busy" | "onClose">) {
  const [asking, setAsking] = React.useState(false);
  const leave = () => {
    if (busy) return;
    if (dirty) setAsking(true);
    else onClose();
  };
  const answer = (gone: boolean) => {
    setAsking(false);
    if (gone) onClose();
  };
  return { asking, leave, answer };
}

type Spot = React.RefObject<HTMLElement | null>;

/** Where the cursor starts: something to fill in, else the safe answer, else the title. */
function firstStop(startAt: "field" | "title", body: Spot, safe: Spot | undefined, heading: Spot) {
  const field = startAt === "field" ? body.current?.querySelector<HTMLElement>(FIELDS) : null;
  return field ?? safe?.current ?? heading.current;
}

/** A question's buttons are off while its work runs, so the cursor waits on its title. */
function useWaitOnTitle(waits: boolean, heading: React.RefObject<HTMLElement | null>) {
  React.useEffect(() => {
    if (waits) heading.current?.focus();
  }, [waits, heading]);
}

/** A new step starts at its top, with its title read out. */
function useStepStart(at: number | undefined, body: React.RefObject<HTMLElement | null>, heading: React.RefObject<HTMLElement | null>) {
  const was = React.useRef(at);
  React.useEffect(() => {
    if (was.current === at) return;
    was.current = at;
    if (body.current) body.current.scrollTop = 0;
    heading.current?.focus();
  }, [at, body, heading]);
}

/**
 * The one frame for everything that opens over or beside a page. It names what
 * it does, keeps its title and buttons in view while the middle scrolls, never
 * loses what was typed without asking, and gives the cursor back to the button
 * it came from.
 */
export function Sheet({ kind = "form", question = LOSE, startAt = "field", wide = false, className, ...rest }: SheetProps) {
  return <Frame kind={kind} question={question} startAt={startAt} wide={wide} className={cn(rest.fills && "md:h-[calc(100dvh-3.5rem)]", className)} role="dialog" {...rest} />;
}

type FrameProps = SheetProps & Required<Pick<SheetProps, "kind" | "question" | "startAt" | "wide">> & { role: "dialog" | "alertdialog" };

function Frame({ open, onClose, kind, dirty, busy, question, startAt, wide, safe, role, modal: dims = false, className, ...rest }: FrameProps) {
  const phone = useIsMobile();
  const body = React.useRef<HTMLDivElement>(null);
  const heading = React.useRef<HTMLHeadingElement>(null);
  const opened = useOpenedFrom();
  const { asking, leave, answer } = useLeaving({ dirty, busy, onClose });
  useStepStart(rest.steps?.at, body, heading);
  const asks = kind === "question";
  const about = React.useId();
  useWaitOnTitle(asks && open && busy === true, heading);
  // A sheet beside the page leaves the page in use. On a phone there is no beside.
  const modal = dims || kind !== "side" || phone;

  const outside = (e: Event) => {
    e.preventDefault();
    if (modal && dirty !== undefined) leave();
  };
  const start = (e: Event) => {
    e.preventDefault();
    opened.remember();
    firstStop(startAt, body, safe, heading)?.focus();
  };
  const panel = (
    <DialogPrimitive.Content
      data-slot="sheet"
      data-kind={kind}
      role={role}
      aria-describedby={asks ? about : undefined}
      className={cn(panelClass(kind, wide), className)}
      onOpenAutoFocus={start}
      onCloseAutoFocus={(e) => { e.preventDefault(); opened.goBack(); }}
      onEscapeKeyDown={(e) => { e.preventDefault(); if (searching(e.target)) empty(e.target); else leave(); }}
      onPointerDownOutside={outside}
      onInteractOutside={(e) => e.preventDefault()}
    >
      {asks ? <Asked {...rest} id={about} body={body} heading={heading} /> : <Inside {...rest} body={body} heading={heading} onLeave={leave} />}
      {dirty !== undefined && <Question open={asking} question={question} onAnswer={answer} />}
    </DialogPrimitive.Content>
  );
  return (
    <DialogPrimitive.Root open={open} modal={modal} onOpenChange={(next) => { if (!next) leave(); }}>
      <DialogPrimitive.Portal><Behind kind={kind} modal={modal}>{panel}</Behind></DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}

/** Escape in a search box with words in it empties the box, and the panel stays. */
const searching = (at: EventTarget | null): at is HTMLInputElement => at instanceof HTMLInputElement && at.type === "search" && at.value !== "";

/** Empties a box as typing would, so the page that holds its words hears of it. */
function empty(box: HTMLInputElement) {
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set?.call(box, "");
  box.dispatchEvent(new Event("input", { bubbles: true }));
}

/** A press on what dims the page would take the cursor out of the panel. */
const keepCursor = (e: React.MouseEvent) => {
  if (e.target === e.currentTarget) e.preventDefault();
};

/** What dims the page, and where in it the panel stands. */
function Behind({ kind, modal, children }: { kind: Kind; modal: boolean; children: React.ReactNode }) {
  if (kind === "side") {
    return <>{modal && <DialogPrimitive.Overlay data-slot="sheet-overlay" onMouseDown={keepCursor} className="fixed inset-0 z-50 bg-scrim" />}{children}</>;
  }
  return (
    <DialogPrimitive.Overlay data-slot="sheet-overlay" onMouseDown={keepCursor} className={cn("fixed inset-0 z-50 flex justify-center bg-scrim md:px-6 md:pt-8 md:pb-6", kind === "form" ? "items-start" : "items-end md:items-center", kind === "question" && "z-60")}>
      {children}
    </DialogPrimitive.Overlay>
  );
}

/** The question whose values to keep has a box of its own. */
const FAILURE = "rounded-md bg-error-surface px-3 py-2 wrap-anywhere has-[[data-slot=saved-first]]:bg-transparent has-[[data-slot=saved-first]]:p-0";

type InsideProps = Pick<SheetProps, "icon" | "title" | "about" | "steps" | "onSubmit" | "footer" | "failure" | "fills" | "children"> & {
  body: React.RefObject<HTMLDivElement | null>;
  heading: React.RefObject<HTMLHeadingElement | null>;
  onLeave: () => void;
};

/** What did not work, above the buttons. */
function Foot({ footer, failure }: Pick<SheetProps, "footer" | "failure">) {
  if (!footer && !failure) return null;
  return (
    <div className="border-t px-5 py-3 max-md:px-4 max-md:pb-[max(0.75rem,env(safe-area-inset-bottom))]">
      {failure && <div role="alert" className={cn("mb-2.5", FAILURE)}>{failure}</div>}
      <div className="flex flex-wrap items-center justify-end gap-2 max-md:*:flex-1">{footer}</div>
    </div>
  );
}

function Inside({ icon: Icon, title, about, steps, onSubmit, footer, failure, fills, body, heading, onLeave, children }: InsideProps) {
  useScrollStop(body, "Content");
  const inside = (
    <>
      <div ref={body} data-slot="sheet-body" className={cn("min-h-0 flex-1 outline-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring", fills ? "flex flex-col overflow-hidden border-t" : "grid auto-rows-max grid-cols-[minmax(0,1fr)] content-start gap-5 overflow-y-auto px-5 pt-1 pb-5 max-md:px-4")}>{children}</div>
      <ToastPlace />
      <Foot footer={footer} failure={failure} />
    </>
  );
  const send = (e: React.KeyboardEvent<HTMLFormElement>) => {
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) e.currentTarget.requestSubmit();
  };
  return (
    <>
      <div className="flex items-start gap-1.5 pt-3.5 pr-3 pb-2 pl-5 max-md:pl-4">
        {steps && steps.at > 0 && <IconButton label="Back" onClick={steps.onBack} className="-ml-2"><ArrowLeft /></IconButton>}
        {Icon && <span aria-hidden className="mr-1 grid size-7.5 shrink-0 place-items-center rounded-md bg-muted text-soft-foreground"><Icon className="size-4" /></span>}
        <div className="min-w-0 flex-1">
          <DialogPrimitive.Title ref={heading} tabIndex={-1} className="line-clamp-2 pt-1 text-lg leading-snug font-semibold wrap-anywhere outline-none">{title}</DialogPrimitive.Title>
          {about && <div className="line-clamp-2 text-muted-foreground wrap-anywhere">{about}</div>}
        </div>
        <IconButton label="Close" onClick={onLeave}><X /></IconButton>
      </div>
      {steps && <Steps names={steps.names} at={steps.at} />}
      {onSubmit ? <Form className="flex min-h-0 flex-1 flex-col gap-0" summaryClass="mx-5 mb-3 shrink-0 max-md:mx-4" onSubmit={onSubmit} onKeyDown={send}>{inside}</Form> : inside}
    </>
  );
}

function Steps({ names, at }: { names: string[]; at: number }) {
  return (
    <ol aria-label="Steps" className="flex flex-wrap gap-x-4.5 gap-y-1.5 px-5 pb-3 text-muted-foreground max-md:px-4">
      {names.map((name, i) => (
        <li key={name} aria-current={i === at ? "step" : undefined} className={cn("flex items-center gap-1.5", i === at && "font-semibold text-foreground")}>
          <span className={cn("grid size-5 place-items-center rounded-full border border-input text-xs", i === at && "border-primary bg-primary text-primary-foreground")}>
            {i < at ? <><Check className="size-3" aria-hidden /><span className="sr-only">Done: </span></> : i + 1}
          </span>
          <span className={cn(i !== at && "max-md:sr-only")}>{name}</span>
        </li>
      ))}
    </ol>
  );
}

/** Shows the message at the bottom here instead: in a sheet, since the page behind is out of use, or over buttons that it would cover. */
export function ToastPlace({ className = "mx-5 mb-2.5 max-md:mx-3" }: { className?: string }) {
  const place = React.useRef<HTMLDivElement>(null);
  React.useEffect(() => placeForToast(place.current!), []);
  return <div ref={place} className={cn("empty:hidden", className)} />;
}

type AskedProps = Omit<InsideProps, "fills" | "icon" | "about" | "steps" | "onLeave"> & { id: string };

function Asked({ id, title, onSubmit, footer, failure, body, heading, children }: AskedProps) {
  useScrollStop(body, "Content");
  const inside = (
    <>
      <div ref={body} data-slot="sheet-body" className="grid min-h-0 flex-1 auto-rows-max grid-cols-[minmax(0,1fr)] content-start gap-3 overflow-y-auto px-5 pt-1.5 pb-1 outline-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring">
        {failure && <div role="alert" className={FAILURE}>{failure}</div>}
        <div id={id} className="grid grid-cols-[minmax(0,1fr)] gap-3 text-soft-foreground wrap-anywhere">{children}</div>
      </div>
      <div className="flex justify-end gap-2 px-5 pt-3 pb-5 max-md:flex-col max-md:pb-[max(1.25rem,env(safe-area-inset-bottom))]">{footer}</div>
    </>
  );
  return (
    <>
      <DialogPrimitive.Title ref={heading} tabIndex={-1} className="px-5 pt-5 text-lg leading-snug font-semibold wrap-anywhere outline-none">{title}</DialogPrimitive.Title>
      {onSubmit ? <Form className="flex min-h-0 flex-1 flex-col gap-0" onSubmit={onSubmit}>{inside}</Form> : inside}
    </>
  );
}

/** Asked before something typed is lost. */
function Question({ open, question, onAnswer }: { open: boolean; question: SheetQuestion; onAnswer: (gone: boolean) => void }) {
  const stay = React.useRef<HTMLButtonElement>(null);
  return (
    <Frame
      role="alertdialog"
      kind="question"
      question={LOSE}
      startAt="field"
      wide={false}
      open={open}
      onClose={() => onAnswer(false)}
      title={question.title}
      safe={stay}
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onAnswer(true)}>{question.leave}</Button>
          <Button ref={stay} type="button" onClick={() => onAnswer(false)}>{question.stay}</Button>
        </>
      }
    >
      {question.text}
    </Frame>
  );
}
