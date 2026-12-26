import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { ArrowLeft } from "lucide-react";

import { Button, IconButton } from "@/components/ui/button";
import { Crumbs, type Crumb } from "@/components/patterns/PageHeader";
import { useIsMobile } from "@/hooks/useIsMobile";
import { useOwnHeading } from "@/lib/pageHeading";
import { cn } from "@/lib/utils";

export interface ReadingHeadProps {
  /** "Back to Assets", and where that goes. Left out where `crumbs` say it. */
  back?: { label: string; onBack: () => void };
  /** The folders it is in, the widest first. */
  crumbs?: Crumb[];
  star?: ReactNode;
  name: string;
  actions: ReactNode;
  /** How it stands, what it is, when it changed and who can open it. */
  line: ReactNode;
  /** The way to the ones before and after it. */
  steps?: ReactNode;
}

/** The word on a button of the head. Where there is little room it is only said. */
export const HeadLabel = ({ children }: { children: ReactNode }) => <span className="@max-[62rem]/head:sr-only">{children}</span>;

/** What stands over a thing to read, in two lines. */
export function ReadingHead({ back, crumbs, star, name, actions, line, steps }: ReadingHeadProps) {
  useOwnHeading();
  const phone = useIsMobile();
  const where = crumbs && <Crumbs crumbs={crumbs} label={`Location of ${name}`} />;
  return (
    <header className="@container/head grid grid-cols-[minmax(0,1fr)] gap-0.5">
      {!phone && where}
      <div className="flex items-start gap-1 max-md:flex-wrap">
        {/* A phone has room for it beside the buttons, above the name. */}
        {phone && where && <div className="min-w-0 flex-1 self-center">{where}</div>}
        {back && <IconButton label={back.label} className="-ml-2" onClick={back.onBack}><ArrowLeft aria-hidden /></IconButton>}
        {star}
        <CutName name={name} />
        <div data-testid="page-header-actions" className="ml-auto flex shrink-0 items-center gap-2 max-md:gap-1 max-md:[&_button]:min-w-11">{actions}</div>
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-muted-foreground">
        {line}
        {steps && <span className="ml-auto">{steps}</span>}
      </div>
    </header>
  );
}

/** A name of any length: one line of it, and the rest on asking. */
function CutName({ name }: { name: string }) {
  const [all, setAll] = useState(false);
  const [cut, setCut] = useState(false);
  const text = useRef<HTMLHeadingElement>(null);
  useLayoutEffect(() => {
    const el = text.current;
    if (el && !all) setCut(el.scrollHeight > el.clientHeight + 2);
  }, [name, all]);
  return (
    <div className="flex min-w-0 flex-1 items-start max-md:order-1 max-md:basis-full md:min-h-control md:items-center">
      <h1 ref={text} tabIndex={-1} className={cn("min-w-0 text-lg font-semibold outline-none wrap-anywhere", !all && "line-clamp-2 md:line-clamp-1")}>{name}</h1>
      {(cut || all) && <Button type="button" variant="link" className="shrink-0 px-1.5" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all"}</Button>}
    </div>
  );
}
