import { toast } from "./toast";

// Work that goes on after the person left its page (#3280): it is asked about
// until it ends, and its end is said at the bottom of whatever page they are on.

export interface JobEnd {
  /** "Version 15 is on staging" */
  text: string;
  /** "Open staging" */
  openLabel?: string;
  open?: () => void;
}

export interface Followed {
  id: string;
  /** Null while it is still going. A refusal is asked again. */
  check: () => Promise<JobEnd | null>;
  every?: number;
}

const following = new Map<string, () => void>();
const onScreen = new Map<string, number>();
/** Work whose end a page has shown. */
const seen = new Set<string>();

/**
 * Says that a page shows this work, so its end needs no message there. An end
 * that was shown is not said later either: it would take the place of the
 * message about what the person did next, and of its Undo.
 */
export function jobOnScreen(id: string, ended = false): () => void {
  if (ended) seen.add(id);
  onScreen.set(id, (onScreen.get(id) ?? 0) + 1);
  return () => {
    const left = (onScreen.get(id) ?? 1) - 1;
    if (left > 0) onScreen.set(id, left);
    else onScreen.delete(id);
  };
}

function say(id: string, { text, openLabel, open }: JobEnd) {
  if (onScreen.has(id) || seen.has(id)) return;
  toast({ text, open: open && { label: openLabel, run: open } });
}

/** Follows one piece of work to its end. Asked for twice, it is followed once. */
export function followJob({ id, check, every = 4_000 }: Followed): () => void {
  const already = following.get(id);
  if (already) return already;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let given = false;
  const stop = () => {
    given = true;
    clearTimeout(timer);
    following.delete(id);
  };
  const ask = async () => {
    const end = await check().catch(() => null);
    if (given) return;
    if (!end) {
      timer = setTimeout(() => void ask(), every);
      return;
    }
    stop();
    say(id, end);
  };
  following.set(id, stop);
  timer = setTimeout(() => void ask(), every);
  return stop;
}
