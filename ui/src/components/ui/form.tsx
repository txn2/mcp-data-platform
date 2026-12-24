import * as React from "react";
import { CircleAlert } from "lucide-react";

import { cn } from "@/lib/utils";

/** What a form knows of one of its fields. */
export interface FieldHandle {
  label: string;
  /** What is wrong with the value now, or "". */
  problem: () => string;
  /** Shows the problem from now on. */
  reveal: () => void;
}

interface FormState {
  register: (controlId: string, field: FieldHandle) => () => void;
}

export const FormContext = React.createContext<FormState | null>(null);

function goTo(controlId: string) {
  const el = document.getElementById(controlId);
  el?.focus();
  el?.scrollIntoView({ block: "center" });
}

/**
 * A form that is sent only when every field in it is right. Each shared field
 * checks itself; on Save the ones that are wrong say so, the first takes the
 * cursor, and more than one are listed at the top with a way to each.
 */
export function Form({ onSubmit, children, className, summaryClass, ...props }: Omit<React.ComponentProps<"form">, "onSubmit"> & { onSubmit: () => void; /** For the list of fields that need a change, where the form is not a plain column. */ summaryClass?: string }) {
  const fields = React.useRef(new Map<string, FieldHandle>());
  const [wrong, setWrong] = React.useState<{ id: string; label: string }[]>([]);
  const state = React.useMemo<FormState>(
    () => ({
      register(id, field) {
        fields.current.set(id, field);
        return () => fields.current.delete(id);
      },
    }),
    [],
  );
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    // A dialog's form lies inside its page's form in React, though not in the page.
    e.stopPropagation();
    const found = [...fields.current]
      .filter(([, f]) => f.problem() !== "")
      .map(([id, f]) => ({ id, label: f.label, field: f, el: document.getElementById(id) }))
      .sort((a, b) => (a.el && b.el && a.el.compareDocumentPosition(b.el) & Node.DOCUMENT_POSITION_PRECEDING ? 1 : -1));
    found.forEach((f) => f.field.reveal());
    setWrong(found.map(({ id, label }) => ({ id, label })));
    if (found[0]) goTo(found[0].id);
    else onSubmit();
  };
  return (
    <FormContext.Provider value={state}>
      <form noValidate className={cn("grid grid-cols-[minmax(0,1fr)] gap-5", className)} onSubmit={submit} {...props}>
        {wrong.length > 1 && (
          <div role="alert" className={cn("flex gap-2 rounded-md bg-error-surface p-3", summaryClass)}>
            <CircleAlert className="mt-0.5 size-4 shrink-0 text-destructive" aria-hidden />
            <div className="grid min-w-0 justify-items-start">
              <b>{wrong.length} fields need a change</b>
              {wrong.map((f) => (
                <button key={f.id} type="button" className="min-h-control cursor-pointer text-left text-link underline underline-offset-2 md:min-h-6" onClick={() => goTo(f.id)}>
                  {f.label}
                </button>
              ))}
            </div>
          </div>
        )}
        {children}
      </form>
    </FormContext.Provider>
  );
}
