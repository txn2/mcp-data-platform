import * as React from "react";
import type { UseQueryResult } from "@tanstack/react-query";

import { readPersonaPage, usePersonaEffect, useSavePersona, type PersonaEffect, type PersonaPage, type PersonaParts } from "@/api/admin/hooks/personaPages";
import { useSavedFirst, type Difference } from "@/components/patterns/SavedFirst";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { useDebounced } from "@/lib/useDebounced";

const CHECK_AFTER = 250;

/** What a change would do, a moment after the last change of it. null: there is nothing to ask. */
export function useEffectOf(name: string, parts: PersonaParts | null) {
  // Compared as text: the parts are made again with every key that is pressed.
  const now = parts && JSON.stringify(parts);
  const asked = useDebounced(now, CHECK_AFTER);
  const settled = React.useMemo(() => (asked ? (JSON.parse(asked) as PersonaParts) : null), [asked]);
  const check = usePersonaEffect(name, settled);
  return { check, /** The answer is about what is on the screen now. */ current: now === asked && check.data !== undefined };
}

interface PartSheetProps {
  p: PersonaPage;
  title: string;
  small?: boolean;
  /** What is saved, or null while nothing is changed. */
  parts: PersonaParts | null;
  /** What to ask the server about, where not every change needs an answer. */
  asks?: PersonaParts | null;
  /** "The roles could not be saved" */
  failed: string;
  said: (now: PersonaPage) => string;
  differ: (was: PersonaPage, theirs: PersonaPage) => Difference[];
  onTheirs: (theirs: PersonaPage) => void;
  onClose: () => void;
  children: React.ReactNode;
  effect?: (effect: PersonaEffect) => React.ReactNode;
}

/** Changes one part of a persona. Before it is saved it says who gains and who loses what. */
export function PartSheet({ title, small, children, effect, failed, ...change }: PartSheetProps) {
  const { asks, check, current, dirty, send, busy, error, clash, refused } = usePart(change);
  const { onClose } = change;
  return (
    <Sheet
      open
      kind={small ? "small" : "form"}
      title={title}
      onClose={onClose}
      dirty={dirty}
      busy={busy}
      onSubmit={send}
      failure={clash ?? (error && `${failed}: ${error}`)}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={clash ? "Choose which values to keep first." : refused} busy={busy && "Saving…"}>{error ? "Try again" : "Save"}</Button></>}
    >
      {children}
      {asks && effect && <Effect check={check} current={current}>{effect}</Effect>}
    </Sheet>
  );
}

function usePart({ p, parts, asks = parts, said, differ, onTheirs, onClose }: Omit<PartSheetProps, "title" | "small" | "children" | "effect" | "failed">) {
  const save = useSavePersona(p.name);
  const { check, current } = useEffectOf(p.name, asks);
  const first = useSavedFirst({ start: p, read: () => readPersonaPage(p.name), differ, onTheirs });
  const refused = asks && current ? check.data?.refused : undefined;
  const send = () => {
    if (!parts) return onClose();
    if (refused) return undefined;
    return save.mutate({ parts, version: first.based.version, said }, { onSuccess: onClose, onError: (e) => void first.caught(e).then((clash) => clash && save.reset()) });
  };
  return { asks, check, current, dirty: parts !== null, send, busy: save.isPending, error: save.error?.message, clash: first.note, refused };
}

function Effect({ check, current, children }: { check: UseQueryResult<PersonaEffect>; current: boolean; children: (effect: PersonaEffect) => React.ReactNode }) {
  if (check.isError) return <Note title="The effect of this change could not be checked.">The server did not respond. <Button type="button" variant="link" size="text" onClick={() => void check.refetch()}>Try again</Button></Note>;
  if (!current || !check.data) return <p role="status" className="text-muted-foreground">Checking the effect…</p>;
  if (check.data.refused) return <Note tone="warn" title="This cannot be saved.">{check.data.refused}</Note>;
  return <div role="status" className="grid gap-2.5">{children(check.data)}</div>;
}
