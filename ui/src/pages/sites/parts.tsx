import type { ReactNode } from "react";
import { Copy, ExternalLink } from "lucide-react";

import { IconButton } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { externalLinkProps } from "@/lib/assetLinks";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { bareAddress, type Navigate } from "./words";

const PRESSED = "inline-flex max-w-full min-w-0 items-center gap-1 rounded-sm text-link outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11";

/** A link to another page of the portal. */
export function PageLink({ to, onNavigate, children, className, label }: { to: string; onNavigate: Navigate; children: ReactNode; className?: string; label?: string }) {
  return <a href={inBase(to)} onClick={openHere(() => onNavigate(to))} aria-label={label} className={cn(PRESSED, className)}>{children}</a>;
}

/**
 * A link to a website, which opens in a new tab. An address that is not one of
 * the web is shown as text: some of them were typed by others.
 */
export function WebLink({ address, children, className, cut = false }: { address: string; children?: ReactNode; className?: string; /** One line, with the rest behind its title. */ cut?: boolean }) {
  const away = externalLinkProps(address);
  const words = children ?? bareAddress(address);
  if (!away.target) return <span className={cn("wrap-anywhere", className)}>{words}</span>;
  return (
    <a href={address} {...away} title={cut ? bareAddress(address) : undefined} className={cn(PRESSED, className)}>
      <span className={cn("min-w-0", cut ? "truncate" : "wrap-anywhere")}>{words}</span>
      <ExternalLink aria-hidden className="size-3.25 shrink-0" />
      <span className="sr-only">, opens in a new tab</span>
    </a>
  );
}

export const Quiet = ({ children, className }: { children: ReactNode; className?: string }) => <span className={cn("text-muted-foreground", className)}>{children}</span>;

/** Copies one text, and says so beside the pointer and to a screen reader. */
export function CopyButton({ text, what, label }: { text: string; /** "The address", as in "The address is copied". */ what: string; label: string }) {
  return <IconButton type="button" variant="ghost" label={label} className="md:size-7" onClick={() => copyText(text, what)}><Copy aria-hidden /></IconButton>;
}
