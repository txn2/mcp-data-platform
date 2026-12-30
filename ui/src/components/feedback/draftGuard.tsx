import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { useLatest } from "@/lib/useLatest";

/** What is asked before something a person wrote is lost. */
export interface DraftQuestion {
  title: string;
  text: string;
  /** Runs when the person lets it go. */
  drop?: () => void;
}

interface Guard {
  hold: (question: DraftQuestion) => () => void;
  leave: (go: () => void) => void;
}

const Drafts = createContext<Guard>({ hold: () => () => {}, leave: (go) => go() });

/** While `question` is set, leaving the panel asks it first. */
export function useDraft(question: DraftQuestion | null) {
  const { hold } = useContext(Drafts);
  const { title, text } = question ?? {};
  const latest = useLatest(question?.drop);
  useEffect(() => (title && text ? hold({ title, text, drop: () => latest.current?.() }) : undefined), [hold, title, text, latest]);
}

/** Runs what closes something a person may be writing in, after asking. */
export const useLeave = () => useContext(Drafts).leave;

/**
 * Everything a person can write in the panel, and the one question asked
 * before it is lost. `leave` runs what was wanted, at once when nothing would
 * be lost.
 */
export function useDraftGuard() {
  const held = useRef(new Set<DraftQuestion>());
  const [asked, setAsked] = useState<{ question: DraftQuestion; go: () => void } | null>(null);
  const hold = useCallback((question: DraftQuestion) => {
    held.current.add(question);
    return () => void held.current.delete(question);
  }, []);
  const leave = useCallback((go: () => void) => {
    const [question] = held.current;
    if (question) setAsked({ question, go });
    else go();
  }, []);
  const value = useMemo(() => ({ hold, leave }), [hold, leave]);
  return {
    leave,
    /** Goes around the panel. */
    guard: (children: ReactNode) => (
      <Drafts.Provider value={value}>
        {children}
        {asked && (
          <Sheet
            open
            kind="small"
            title={asked.question.title}
            dirty={false}
            onClose={() => setAsked(null)}
            footer={
              <>
                <Button type="button" variant="outline" onClick={() => { setAsked(null); asked.question.drop?.(); asked.go(); }}>Discard</Button>
                <Button type="button" onClick={() => setAsked(null)}>Keep editing</Button>
              </>
            }
          >
            <p>{asked.question.text}</p>
          </Sheet>
        )}
      </Drafts.Provider>
    ),
  };
}
