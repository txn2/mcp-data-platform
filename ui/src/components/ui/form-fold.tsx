import * as React from "react";
import { ChevronDown, ChevronRight } from "lucide-react";

import { Button } from "./button";
import { FormContext, type FormState } from "./form";

/**
 * Fields that few people need, folded away. They stay part of the form: one
 * that is wrong opens the fold when the form goes to it.
 */
export function FormFold({ label, about, open: start = false, children }: {
  label: string;
  /** Who needs what is inside, shown while it is closed. */
  about?: string;
  open?: boolean;
  children: React.ReactNode;
}) {
  const id = React.useId();
  const form = React.useContext(FormContext);
  const [open, setOpen] = React.useState(start);
  const inside = React.useMemo<FormState | null>(
    () => form && { register: (control, field) => form.register(control, { ...field, reveal: () => { setOpen(true); field.reveal(); } }) },
    [form],
  );
  const Arrow = open ? ChevronDown : ChevronRight;
  return (
    <div data-slot="form-fold" className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
      <div className="flex flex-wrap items-center gap-x-2">
        <Button type="button" variant="link" wrap className="px-0" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}><Arrow aria-hidden />{label}</Button>
        {!open && about && <span className="text-xs text-muted-foreground">{about}</span>}
      </div>
      <div id={id} hidden={!open} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-5">
        <FormContext.Provider value={inside}>{children}</FormContext.Provider>
      </div>
    </div>
  );
}
