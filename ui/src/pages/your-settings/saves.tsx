import { useRef, useState } from "react";
import { notifyManager } from "@tanstack/react-query";
import { Check, CircleAlert } from "lucide-react";

const SHOWN_MS = 2_500;

export interface Save {
  is: "busy" | "ok" | "bad";
  /** After a failure: what is still true, as a value in words. */
  still?: string;
}

/** Runs once the page has what the server answered, so that the choice before does not flash up in between. */
export const afterAnswer = (run: () => void) => notifyManager.schedule(run);

/**
 * Each change is saved by itself and says beside it how that went. Of two for
 * the same thing, only the newer one is told.
 */
export function useSaves() {
  const [saves, setSaves] = useState<Record<string, Save | undefined>>({});
  const turns = useRef(0);
  const newest = useRef<Record<string, number>>({});
  const put = (key: string, turn: number, save?: Save) => {
    if (newest.current[key] === turn) setSaves((all) => ({ ...all, [key]: save }));
  };
  const run = (key: string, saving: Promise<unknown>, still: () => string | undefined, saved?: () => void) => {
    const turn = ++turns.current;
    newest.current[key] = turn;
    put(key, turn, { is: "busy" });
    saving.then(
      () => {
        put(key, turn, { is: "ok" });
        setTimeout(() => put(key, turn), SHOWN_MS);
        saved?.();
      },
      () => put(key, turn, { is: "bad", still: still() }),
    );
  };
  /** Takes away what is said of others, which a newer change made out of date. */
  const forget = (keys: string[]) => {
    keys.forEach((key) => { newest.current[key] = ++turns.current; });
    setSaves((all) => Object.fromEntries(Object.entries(all).filter(([key]) => !keys.includes(key))));
  };
  return { saves, run, forget };
}

/** How saving went, beside what was changed. */
export function SaveNote({ save }: { save?: Save }) {
  const bad = save?.is === "bad";
  return (
    <>
      <span role="status" className="text-xs text-muted-foreground empty:hidden">
        {save?.is === "busy" && "Saving…"}
        {save?.is === "ok" && <><Check aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />Saved</>}
      </span>
      {bad && (
        <span role="alert" className="text-xs text-destructive">
          <CircleAlert aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />Not saved. {save.still ? `It is still “${save.still}”.` : "Nothing was changed."}
        </span>
      )}
    </>
  );
}
