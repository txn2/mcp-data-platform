import { useEffect, useRef } from "react";

import { LONGEST, SHORTEST, useFound, useKindsHeld } from "@/api/portal/hooks/knowledgeSearch";
import { useAhead, wordsKey } from "@/lib/useAhead";
import { useLatest } from "@/lib/useLatest";
import { rememberSearch } from "@/pages/search/lately";
import { useAuthStore } from "@/stores/auth";
import type { KnowledgePageProps } from "../parts/KnowledgeFrame";
import { askedPath, readAsked, type Asked } from "./address";

const PAUSE = 450;

/** What is typed, and what the address asks for a moment later. */
function useWords(words: string, ask: (words: string) => void) {
  const { value: typed, set: setTyped, sent } = useAhead(words, wordsKey);
  const latest = useLatest(ask);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  const now = (text: string) => {
    clearTimeout(timer.current);
    sent(text);
    latest.current(text.trim());
  };
  return {
    typed,
    now: () => now(typed),
    type: (text: string) => {
      const next = text.slice(0, LONGEST);
      setTyped(next);
      clearTimeout(timer.current);
      timer.current = setTimeout(() => now(next), PAUSE);
    },
  };
}

/** The search of the whole section: what is asked, what was found, and what there is to search. */
export function useAsked({ currentPath, onNavigate }: KnowledgePageProps) {
  const asked = readAsked(currentPath);
  const change = (next: Partial<Asked>) => onNavigate(askedPath({ ...asked, ...next }), { replace: true });
  const box = useWords(asked.words, (words) => words !== asked.words && change({ words }));
  const found = useFound(asked);
  const held = useKindsHeld();
  const who = useAuthStore((s) => s.user?.email ?? "");
  const searches = asked.words.length >= SHORTEST || (asked.words === "" && asked.terms.length > 0);
  const { isSuccess, isPlaceholderData } = found;
  useEffect(() => {
    if (searches && isSuccess && !isPlaceholderData) rememberSearch(who, asked.words);
  }, [searches, isSuccess, isPlaceholderData, who, asked.words]);
  return { asked, change, box, held, searches, answer: searches ? found.data : undefined, failed: searches && found.isError, error: found.error, busy: searches && found.isFetching && (found.isPending || isPlaceholderData), again: () => void found.refetch() };
}

export type Search = ReturnType<typeof useAsked>;
