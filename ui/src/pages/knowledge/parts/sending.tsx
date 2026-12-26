import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { capital } from "@/lib/scheduleWords";

/** Why something failed, as a sentence. Reasons of the server often begin in lower case and have no full stop. */
export const messageOf = (error: unknown) => capital(error instanceof Error && error.message ? error.message : "The connection was lost").replace(/[^.!?…]$/, "$&.");

/** Runs what a question was answered with. The question stays open and says what was not done when it fails. */
export const orSay = (failed: string, run: () => Promise<unknown>): Promise<void> =>
  run().then(() => undefined, (error: unknown) => { throw new Error(`${failed}. ${messageOf(error)} Nothing was changed.`); });

/** Runs what a form sends, and keeps the form open with what went wrong. */
export function useSending(send: () => Promise<unknown>, failed: string, say: (error: unknown) => string = messageOf) {
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<ReactNode>(null);
  const submit = async () => {
    setBusy(true);
    setFailure(null);
    try {
      await send();
    } catch (error) {
      setFailure(<><b>{failed}.</b> {say(error)}</>);
    } finally {
      setBusy(false);
    }
  };
  return { busy, failure, submit: () => void submit() };
}

export function FormButtons({ busy, label, doing, onCancel, failed }: { busy: boolean; label: string; doing: string; onCancel: () => void; failed: boolean }) {
  return (
    <>
      <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>Cancel</Button>
      <Button type="submit" busy={busy && doing}>{failed ? "Try again" : label}</Button>
    </>
  );
}

/** A form with one or two choices, over the page they are about. */
export function SmallForm({ title, about, dirty, label, doing, failed, say, onSend, onClose, children }: {
  title: string;
  about?: ReactNode;
  dirty: boolean;
  /** What the button does: "Save". */
  label: string;
  doing: string;
  /** "It was not saved" */
  failed: string;
  /** Says why, where the error alone would not help. */
  say?: (error: unknown) => string;
  /**
   * Throws an error that says why it did not work, or answers "stay" when a field says it. The form then stays open,
   * and closes otherwise. A function in the answer runs after that, to go somewhere: until then what is typed counts as unsaved.
   */
  onSend: () => Promise<void | "stay" | (() => void)>;
  onClose: () => void;
  children: ReactNode;
}) {
  const release = useUnsavedChangesGuard(dirty);
  const { busy, failure, submit } = useSending(async () => {
    const next = await onSend();
    if (next === "stay") return;
    release();
    onClose();
    next?.();
  }, failed, say);
  return (
    <Sheet
      open
      kind="small"
      onClose={onClose}
      title={title}
      about={about}
      dirty={dirty}
      busy={busy}
      failure={failure}
      onSubmit={submit}
      footer={<FormButtons busy={busy} label={label} doing={doing} onCancel={onClose} failed={failure !== null} />}
    >
      {children}
    </Sheet>
  );
}
