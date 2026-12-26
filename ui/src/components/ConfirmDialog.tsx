import { type ReactNode, type RefObject, useEffect, useLayoutEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { hasOwnBox, sayDoing, typedRight, wordToType } from "@/lib/question";
import { sayCount } from "@/lib/values";

const FIRST = 5;

export interface ConfirmDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Names the thing: Delete “Store reports”? `nameInTitle` writes the name. */
  title: string;
  /** What happens, and whether it can be brought back. */
  description?: ReactNode;
  /** Repeats the action: "Delete collection". */
  confirmLabel?: string;
  cancelLabel?: string;
  /** What the button says while it runs, when the label's first word does not give it. */
  busyLabel?: string;
  destructive?: boolean;
  loading?: boolean;
  /** What it does is still being worked out: only the answer that does it waits. */
  checking?: boolean;
  /** Why the last try failed, and what is still true. */
  error?: ReactNode;
  /** The name of the thing. One too long for a title gets a box of its own. */
  name?: string;
  /** What else it touches, by name. */
  affected?: { label: string; items: string[] };
  /** Gone for good, with something in it: `name` is typed before the button works. */
  typeName?: boolean;
  /** It cannot be done now. The description says why and what to do, and there is no button for it. */
  blocked?: boolean;
  /** A third answer, for a question with two ways to go on. */
  other?: { label: string; onPress: () => void };
  /** A promise that is refused keeps the question open and says why. */
  onConfirm?: () => void | Promise<void>;
}

/** The first few by name, and the rest one press away. */
function Affected({ label, items }: { label: string; items: string[] }) {
  const [all, setAll] = useState(false);
  const list = useRef<HTMLUListElement>(null);
  const more = items.length > FIRST;
  const showAll = () => {
    setAll(true);
    list.current?.focus();
  };
  return (
    <div className="grid min-w-0 justify-items-start gap-1.5 text-foreground">
      <span className="font-semibold">{label}{more && ` (${sayCount(items.length)})`}</span>
      <ul ref={list} tabIndex={0} aria-label={label} className="max-h-45 w-full overflow-y-auto rounded-md border px-2.5 py-1">
        {(all ? items : items.slice(0, FIRST)).map((item, i) => <li key={`${i}-${item}`} className="truncate py-1" title={item}>{item}</li>)}
      </ul>
      {more && !all && <Button type="button" variant="link" className="px-0" onClick={showAll}>Show all {sayCount(items.length)}</Button>}
    </div>
  );
}

/** Runs what was confirmed once at a time, and keeps what a refused promise said. */
function useRun(open: boolean, loading: boolean, checking: boolean, onConfirm: ConfirmDialogProps["onConfirm"]) {
  const [busy, setBusy] = useState(false);
  const [refused, setRefused] = useState("");
  const [typed, setTyped] = useState("");
  useEffect(() => {
    if (open) return;
    setRefused("");
    setTyped("");
  }, [open]);
  const running = busy || loading;
  const run = async () => {
    if (running || checking || !onConfirm) return;
    setBusy(true);
    setRefused("");
    try {
      await onConfirm();
    } catch (err) {
      setRefused(err instanceof Error && err.message ? err.message : "The action could not be completed.");
    } finally {
      setBusy(false);
    }
  };
  return { running, refused, run, typed, setTyped };
}

/**
 * The one question asked before something is done that matters. The title names
 * the thing, the button repeats the action, and the cursor starts on the answer
 * that changes nothing. It stays while the work runs, so the result is seen,
 * and a failure is said in it with a way to try again.
 */
export function ConfirmDialog(props: ConfirmDialogProps) {
  const { open, onOpenChange, title, loading = false, checking = false, error, name = "", typeName, blocked, onConfirm } = props;
  const { running, refused, run, typed, setTyped } = useRun(open, loading, checking, onConfirm);
  const safe = useRef<HTMLButtonElement>(null);
  const failure = running ? null : error || refused;
  const close = () => onOpenChange(false);
  return (
    <Sheet
      kind="question"
      open={open}
      onClose={close}
      title={title}
      busy={running}
      safe={safe}
      failure={failure}
      onSubmit={blocked ? undefined : () => void run()}
      footer={<Answers {...props} safe={safe} running={running} failed={Boolean(failure)} off={typeName === true && !typedRight(typed, name)} onSafe={close} />}
    >
      <Said {...props} typed={typed} onType={(text) => { if (!running) setTyped(text); }} />
    </Sheet>
  );
}

/** What happens, what else it touches, and the name to type where one is asked for. */
function Said({ name, description, affected, typeName, typed, onType }: ConfirmDialogProps & { typed: string; onType: (text: string) => void }) {
  return (
    <>
      {hasOwnBox(name) && <p className="rounded-md border px-2.5 py-2 text-foreground">{name}</p>}
      {description && <div>{description}</div>}
      {affected && affected.items.length > 0 && <Affected {...affected} />}
      {typeName && name !== undefined && <TextField label={`Type “${wordToType(name)}” to confirm`} required value={typed} onChange={onType} />}
    </>
  );
}

interface AnswersProps extends ConfirmDialogProps {
  safe: RefObject<HTMLButtonElement | null>;
  running: boolean;
  failed: boolean;
  /** The name is not typed yet. */
  off: boolean;
  onSafe: () => void;
}

function Answers({ confirmLabel = "Confirm", busyLabel = sayDoing(confirmLabel), blocked, cancelLabel = blocked ? "Close" : "Cancel", destructive = false, checking = false, other, safe, running, failed, off, onSafe }: AnswersProps) {
  return (
    <>
      <Button ref={safe} type="button" variant="outline" className="max-md:order-last" disabled={running} onClick={onSafe}>{cancelLabel}</Button>
      {other && <Button type="button" variant="outline" disabled={running} onClick={other.onPress}>{other.label}</Button>}
      {!blocked && <Act destructive={destructive} running={running} checking={checking} failed={failed} off={off} label={confirmLabel} doing={busyLabel} />}
    </>
  );
}

function Act({ destructive, running, checking, failed, off, label, doing }: { destructive: boolean; running: boolean; checking: boolean; failed: boolean; off: boolean; label: string; doing: string }) {
  const button = useRef<HTMLButtonElement>(null);
  const ran = useRef(false);
  // The buttons were off while it ran, so the cursor comes back to this one as soon as it is on again.
  useLayoutEffect(() => {
    if (ran.current && !running && failed) button.current?.focus();
    ran.current = running;
  }, [running, failed]);
  return (
    <Button ref={button} type="submit" variant={destructive ? "destructive" : "default"} busy={running ? doing : checking && "Checking…"} disabled={running || checking || off}>
      {failed ? "Try again" : label}
    </Button>
  );
}
