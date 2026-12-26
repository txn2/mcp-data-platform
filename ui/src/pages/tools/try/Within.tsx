import { useContext, useMemo } from "react";

import { FormContext } from "@/components/ui/form";
import { useLatest } from "@/lib/useLatest";

/**
 * A part of the form. Its fields say where they are when something is wrong
 * with them ("Lines, 2, Item"), and `onReveal` opens the part before one of
 * them takes the cursor.
 */
export function Within({ place, onReveal, children }: { place?: string; onReveal?: () => void; children: React.ReactNode }) {
  const form = useContext(FormContext);
  const reveal = useLatest(onReveal);
  const state = useMemo(() => form && {
    register: (id: string, field: Parameters<typeof form.register>[1]) => form.register(id, {
      ...field,
      label: place ? `${place}, ${field.label}` : field.label,
      reveal: () => { reveal.current?.(); field.reveal(); },
    }),
  }, [form, place, reveal]);
  return <FormContext.Provider value={state}>{children}</FormContext.Provider>;
}
