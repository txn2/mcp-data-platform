import { type ReactNode, useId } from "react";

import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";

const NEEDS_CONTENTS = 3;

export interface HelpSection {
  title?: string;
  text: ReactNode;
}

export interface HelpDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  /** Help in parts. More than three are listed at the top, with a way to each. */
  sections?: HelpSection[];
  /** Help that is not in parts, such as a table. */
  children?: ReactNode;
}

/** Longer help than fits under a field. There is nothing to answer, so a press on the page behind closes it. */
export function HelpDialog({ open, onOpenChange, title, sections = [], children }: HelpDialogProps) {
  const id = useId();
  const listed = sections.length > NEEDS_CONTENTS;
  const close = () => onOpenChange(false);
  const goTo = (i: number) => {
    const heading = document.getElementById(`${id}-${i}`);
    heading?.focus();
    heading?.scrollIntoView({ block: "start" });
  };
  return (
    <Sheet open={open} onClose={close} title={title} dirty={false} startAt="title" className="md:max-w-2xl" footer={<Button type="button" variant="outline" onClick={close}>Close</Button>}>
      {listed && (
        <nav aria-label="In this help" className="grid justify-items-start rounded-md border px-3 py-2">
          {sections.map((s, i) => s.title && <Button key={s.title} type="button" variant="link" wrap className="px-0 md:min-h-7 md:py-0.5" onClick={() => goTo(i)}>{s.title}</Button>)}
        </nav>
      )}
      {sections.map((s, i) => (
        <section key={s.title ?? i} className="max-w-[62ch] leading-relaxed">
          {s.title && <h3 id={`${id}-${i}`} tabIndex={-1} className="mb-1 scroll-mt-1 text-base font-semibold outline-none">{s.title}</h3>}
          <div>{s.text}</div>
        </section>
      ))}
      {children && <div className="leading-relaxed">{children}</div>}
    </Sheet>
  );
}
