import * as React from "react";
import { ArrowLeft, type LucideIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useOwnHeading } from "@/lib/pageHeading";
import { PaneButton } from "./PaneButton";

/** A page above this one. */
export interface Crumb {
  label: string;
  onOpen: () => void;
}

/**
 * How the page of one thing begins: where it belongs, its name, how it stands
 * and what can be done with it. It draws the page's own heading.
 */
export function PageHeader({
  backLabel,
  onBack,
  crumbs = [],
  breadcrumb,
  icon,
  title,
  urn,
  subtitle,
  marks,
  actions,
  within = false,
}: {
  backLabel?: string;
  onBack?: () => void;
  crumbs?: Crumb[];
  /** Where it belongs, for a page that draws that itself. */
  breadcrumb?: React.ReactNode;
  icon?: LucideIcon;
  title: React.ReactNode;
  /** What identifies it, letter by letter. */
  urn?: string;
  /** How it stands, or what kind of thing it is. */
  subtitle?: React.ReactNode;
  /** Badges beside the name, which are no part of it. */
  marks?: React.ReactNode;
  actions?: React.ReactNode;
  /** Inside another page, which has the main heading itself. */
  within?: boolean;
}) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      {onBack && <BackButton label={backLabel} onBack={onBack} />}
      {crumbs.length > 0 && <Crumbs crumbs={crumbs} label={typeof title === "string" ? `Where ${title} is` : "Where this is"} />}
      {breadcrumb}
      <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
        <div className="min-w-0 flex-1 basis-50">
          <Name icon={icon} within={within} marks={marks}>{title}</Name>
          <UnderName urn={urn} subtitle={subtitle} />
        </div>
        {!within && <PaneButton />}
        {/* They go to a line of their own rather than off the screen (#1693). On
            a phone the main one fills it, and a menu alone stays by the name. */}
        {actions && <div data-testid="page-header-actions" className="flex min-w-0 flex-wrap items-center gap-2 max-md:not-has-[>:only-child[aria-haspopup=menu]]:w-full max-md:*:[span]:flex-1 max-md:*:data-[variant=default]:flex-1 max-md:[&>span>button:first-child]:flex-1">{actions}</div>}
      </div>
    </div>
  );
}

const UnderName = ({ urn, subtitle }: { urn?: string; subtitle?: React.ReactNode }) => (
  <>
    {urn && <p className="font-mono text-code break-all text-muted-foreground">{urn}</p>}
    {subtitle && <div className="mt-0.5 text-muted-foreground wrap-anywhere">{subtitle}</div>}
  </>
);

function Name({ icon: Icon, within, marks, children }: { icon?: LucideIcon; within: boolean; marks?: React.ReactNode; children: React.ReactNode }) {
  const Heading = within ? "h2" : PageTitle;
  const name = (
    <Heading tabIndex={-1} className="flex items-start gap-2 text-lg font-semibold outline-none">
      {Icon && <Icon aria-hidden className="mt-1 size-4.5 shrink-0 text-muted-foreground" />}
      {/* Its own box: what lies in a row does not shrink below its longest
          word, so a name without a space would push the page wider (#2463). */}
      <span title={typeof children === "string" ? children : undefined} className="line-clamp-3 min-w-0 wrap-anywhere">{children}</span>
    </Heading>
  );
  return marks ? <div className="flex flex-wrap items-center gap-2">{name}{marks}</div> : name;
}

function BackButton({ label = "Back", onBack }: { label?: string; onBack: () => void }) {
  return <Button type="button" variant="ghost" className="-ml-2 w-fit px-2 text-muted-foreground md:h-7" onClick={onBack}><ArrowLeft aria-hidden />{label}</Button>;
}

function PageTitle(props: React.ComponentProps<"h1">) {
  useOwnHeading();
  return <h1 {...props} />;
}

export function Crumbs({ crumbs, label }: { crumbs: Crumb[]; label: string }) {
  return (
    <nav aria-label={label} className="flex flex-wrap items-center text-muted-foreground">
      {crumbs.map((c, i) => (
        <React.Fragment key={c.label}>
          {i > 0 && <span aria-hidden className="px-1">/</span>}
          <Button type="button" variant="link" wrap className="-ml-1 min-w-control justify-start px-1 py-0 md:min-w-0 font-normal text-muted-foreground no-underline hover:underline md:min-h-6.5" onClick={c.onOpen}>{crumbs.length === 1 && <ArrowLeft aria-hidden />}{c.label}</Button>
        </React.Fragment>
      ))}
    </nav>
  );
}
