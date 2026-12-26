import { useState } from "react";
import { useMutation } from "@tanstack/react-query";

import { toastWithUndo } from "@/api/changes";
import type { Nouns } from "@/lib/list";
import { plural } from "@/lib/values";
import { nameOrCount } from "../parts/words";

interface Named {
  id: string;
  name: string;
}

/** What a change to several did not do. */
export interface Partly<T = Named> {
  title: string;
  none: boolean;
  reasons: { why: string; items: T[] }[];
}

export interface Said {
  /** "Tag added to 9 assets", with what it was done to. */
  done: (what: string) => string;
  /** "changed" */
  did: string;
}

export interface Answer {
  applied: string[];
  skipped: { id: string; reason: string }[];
  undo?: () => Promise<unknown>;
}

const sentence = (why: string) => why.replace(/\.$/, "");

function leftOut<T extends Named>(items: T[], skipped: Answer["skipped"]): Partly<T>["reasons"] {
  const by = new Map<string, T[]>();
  for (const { id, reason } of skipped) {
    const item = items.find((a) => a.id === id);
    if (item) by.set(reason, [...(by.get(reason) ?? []), item]);
  }
  return [...by].map(([why, of]) => ({ why: sentence(why), items: of }));
}

/**
 * Changes things and says what came of it: a message with Undo for what was
 * done, and what was not, with why, for the list to show.
 */
export function useChangeMany<T extends Named, C>(items: T[], { nouns, send, after, onDone }: {
  nouns: Nouns;
  send: (ids: string[], change: C) => Promise<Answer>;
  /** Reads again what may have changed. */
  after: () => void;
  onDone: (applied: string[], left: Partly<T> | null) => void;
}) {
  const [one, many] = nouns;
  const change = useMutation({ mutationFn: (does: C) => send(items.map((a) => a.id), does), onSettled: after });
  const [failure, setFailure] = useState("");
  const run = (does: C, { done, did }: Said) => {
    setFailure("");
    change.mutate(does, {
      onError: (e) => setFailure(`Nothing was ${did}. ${e.message}`),
      onSuccess: ({ applied, skipped, undo }) => {
        const on = items.filter((a) => applied.includes(a.id));
        const n = skipped.length;
        if (on.length === 0 && items.length === 1) {
          setFailure(`Nothing was ${did}: ${skipped[0]?.reason ?? `the ${one} is not there any more`}.`);
          return;
        }
        if (on.length) toastWithUndo(done(nameOrCount(on, one, many)), undo, after);
        onDone(applied, n === 0 ? null : {
          none: on.length === 0,
          title: on.length ? `${done(plural(on.length, one, many))}. ${plural(n, "was", "were")} not ${did}.` : `Nothing was ${did}`,
          reasons: leftOut(items, skipped),
        });
      },
    });
  };
  return { run, busy: change.isPending, failure };
}
