import type { ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { wordsOf } from "./words";

export interface FormSheetProps {
  title: string;
  about?: ReactNode;
  /** What the button does, and what it says while it does it. */
  act: string;
  acting: string;
  /** "The environment is still online", over the reason. */
  fault: string;
  /** It takes something away from visitors, or deletes it. */
  danger?: boolean;
  dirty: boolean;
  busy: boolean;
  /** Why it was not saved. Left out where the reason stands at a field. */
  error?: Error | null | false;
  /** What to settle first, such as somebody else's change. */
  note?: ReactNode;
  onSubmit: () => void;
  onClose: () => void;
  children: ReactNode;
}

/** A small form about a site, with one button that carries it out. */
export function FormSheet({ title, about, act, acting, fault, danger, dirty, busy, error, note, onSubmit, onClose, children }: FormSheetProps) {
  return (
    <Sheet
      open
      onClose={onClose}
      title={title}
      about={about}
      dirty={dirty}
      busy={busy}
      onSubmit={onSubmit}
      failure={note || (error && <Note tone="error" title={fault}>{wordsOf(error)}</Note>)}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button><Button type="submit" variant={danger ? "destructive" : "default"} busy={busy && acting}>{act}</Button></>}
    >
      {children}
    </Sheet>
  );
}
