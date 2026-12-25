import { useEffect, useRef, useState } from "react";

import { tryBotCheck } from "@/api/admin/hooks/botCheck";
import type { BotCheck } from "@/api/admin/types";
import { saySaveFailed } from "@/lib/detail";
import { solve } from "@/lib/puzzle";

export interface Tried {
  running: boolean;
  ok?: boolean;
  /** How long this browser took. */
  seconds?: number;
  /** What the try of a service shows, and what it does not. */
  says?: string;
  /** The service's own reasons. */
  answered?: string;
  failed?: string;
}

/** Nobody waits longer than this for a puzzle, so it is not worth measuring. */
export const LONGEST_SECONDS = 60;

async function tryOne(check: BotCheck, stop: AbortSignal): Promise<Tried> {
  if (check.provider !== "pow") {
    const { secret_works, says, answered } = await tryBotCheck({ provider: check.provider, secret_name: check.secret_name });
    return { running: false, ok: secret_works, says, answered: answered.join(", ") };
  }
  const { challenge } = await tryBotCheck({ provider: "pow", difficulty: check.difficulty });
  const from = performance.now();
  const ok = await solve(challenge!, stop);
  return { running: false, ok, seconds: (performance.now() - from) / 1000 };
}

/** Tries checks, each by its name. A puzzle stops when the page is left. */
export function useTry() {
  const [tried, setTried] = useState<Record<string, Tried>>({});
  const leaving = useRef<AbortController | null>(null);
  useEffect(() => {
    const left = new AbortController();
    leaving.current = left;
    return () => left.abort();
  }, []);
  const run = async (check: BotCheck) => {
    const say = (t: Tried) => setTried((all) => ({ ...all, [check.name]: t }));
    say({ running: true });
    const stop = AbortSignal.any([leaving.current!.signal, AbortSignal.timeout(LONGEST_SECONDS * 1000)]);
    say(await tryOne(check, stop).catch((err: unknown) => ({ running: false, failed: saySaveFailed(err) })));
  };
  const forget = (name: string) => setTried(({ [name]: _, ...rest }) => rest);
  return { tried, run, forget };
}
