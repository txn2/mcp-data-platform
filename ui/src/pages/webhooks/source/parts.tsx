import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { SectionCard } from "@/components/patterns/SectionCard";
import type { FactOf } from "./senderFacts";
import { Fact, Facts } from "@/components/ui/values";

// Small parts that the cards of a source share.

/** One card of the page. */
export const Part = ({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) => (
  <SectionCard title={title} action={action}><div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">{children}</div></SectionCard>
);

export const Known = ({ facts }: { facts: FactOf[] }) => <Facts>{facts.map(([label, says]) => <Fact key={label} label={label}>{says}</Fact>)}</Facts>;

/** A text of a program, folded until somebody asks for it. */
export function Folded({ show, hide, label, children }: { show: string; hide: string; label: string; children: string }) {
  const [open, setOpen] = useState(false);
  return (
    <div>
      <Button type="button" variant="link" className="px-0" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? hide : show}</Button>
      {open && <pre tabIndex={0} aria-label={label} className="max-h-60 overflow-auto rounded-md border bg-background p-2.5 text-code whitespace-pre-wrap wrap-anywhere">{children}</pre>}
    </div>
  );
}

export const Soft = ({ children }: { children: ReactNode }) => <p className="text-xs text-muted-foreground">{children}</p>;
export const Below = ({ children }: { children: ReactNode }) => <span className="block text-xs text-muted-foreground">{children}</span>;
export const Row = ({ children }: { children: ReactNode }) => <div className="flex flex-wrap items-center gap-2">{children}</div>;
