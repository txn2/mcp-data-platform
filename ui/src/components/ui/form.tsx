import * as React from "react";
import { CircleAlert } from "lucide-react";

import { cn } from "@/lib/utils";

/** What a form knows of one of its fields. */
export interface FieldHandle {
  label: string;
  /** What is wrong with the value now, or "". */
  problem: () => string;
  /** Nothing is entered yet, and something has to be. */
  needed?: () => boolean;
  /** Shows the problem from now on. */
  reveal: () => void;
}

export interface FormState {
  register: (controlId: string, field: FieldHandle) => () => void;
}

/** A field that stops the form from being sent. */
export interface OpenField {
  id: string;
  label: string;
  /** It is only empty, not wrong. */
  needed: boolean;
  /** Goes there and says what is wrong. */
  show: () => void;
}

export const FormContext = React.createContext<FormState | null>(null);

function goTo(controlId: string) {
  const el = document.getElementById(controlId);
  const go = () => {
    el?.focus();
    el?.scrollIntoView({ block: "center" });
  };
  // One that is folded away is opened first.
  if (el?.closest("[hidden]")) requestAnimationFrame(go);
  else go();
}

type Fields = Map<string, FieldHandle>;

/** The fields that are not right, from the top of the page down. */
const notRight = (fields: Fields) =>
  [...fields]
    .filter(([, f]) => f.problem() !== "")
    .map(([id, f]) => ({ id, label: f.label, field: f, el: document.getElementById(id) }))
    .sort((a, b) => (a.el && b.el && a.el.compareDocumentPosition(b.el) & Node.DOCUMENT_POSITION_PRECEDING ? 1 : -1));

/** Tells the page which fields are open, each time that changes. */
function useOpenFields(fields: React.RefObject<Fields>, tell?: (open: OpenField[]) => void) {
  const told = React.useRef("");
  React.useEffect(() => {
    if (!tell) return;
    const open = notRight(fields.current).map(({ id, label, field }) => ({ id, label, needed: field.needed?.() ?? false, show: () => { field.reveal(); goTo(id); } }));
    const key = JSON.stringify(open.map((f) => [f.id, f.label, f.needed]));
    if (key === told.current) return;
    told.current = key;
    tell(open);
  });
}

/**
 * A form that is sent only when every field in it is right. Each shared field
 * checks itself; on Save the ones that are wrong say so, the first takes the
 * cursor, and more than one are listed at the top with a way to each.
 */
export function Form({ onSubmit, onOpenFields, children, className, summaryClass, ...props }: Omit<React.ComponentProps<"form">, "onSubmit"> & {
  onSubmit: () => void;
  /** For a page that says beside the form what is still missing. The page has to draw the form again when a value changes. */
  onOpenFields?: (open: OpenField[]) => void;
  /** For the list of fields that need a change, where the form is not a plain column. */
  summaryClass?: string;
}) {
  const fields = React.useRef<Fields>(new Map());
  useOpenFields(fields, onOpenFields);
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
    const found = notRight(fields.current);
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
            <div className="flex min-w-0 flex-col items-start">
              <b>{wrong.length} fields need attention</b>
              {wrong.map((f) => (
                <button key={f.id} type="button" className="min-h-control min-w-control cursor-pointer text-left text-link underline underline-offset-2 md:min-h-6" onClick={() => goTo(f.id)}>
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
