import { useState } from "react";

interface Then<T> {
  onDone: (answer: T) => void;
  /** Words for a refusal the form knows better, or null. */
  onFailed?: (error: Error) => string | null;
}

/**
 * Sends what a form holds, and says why it was not taken. The form stays open
 * with everything in it, so its button is the way to try again.
 */
export function useSending(what: string) {
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const run = async <T,>(send: () => Promise<T>, { onDone, onFailed }: Then<T>) => {
    setBusy(true);
    setFailure("");
    let answer: T;
    try {
      answer = await send();
    } catch (e) {
      const error = e instanceof Error ? e : new Error(String(e));
      setFailure(onFailed?.(error) ?? `${what}. ${error.message}`);
      return;
    } finally {
      setBusy(false);
    }
    onDone(answer);
  };
  return { busy, failure, run: <T,>(send: () => Promise<T>, then: Then<T>) => void run(send, then) };
}
