import { createContext, useContext, type ReactNode } from "react";

import { Button, type ButtonProps } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";

/** Opens another page of the portal from anywhere in Settings. */
export const GoContext = createContext<(path: string) => void>(() => {});

/** A link to another page of the portal. */
export function GoTo({ to, children, variant = "link", ...rest }: { to: string; children: ReactNode; label?: string } & Pick<ButtonProps, "variant" | "size" | "className">) {
  const go = useContext(GoContext);
  const { label, ...button } = rest;
  return (
    <Button asChild variant={variant} {...button}>
      <a href={inBase(to)} aria-label={label} onClick={openHere(() => go(to))}>{children}</a>
    </Button>
  );
}

/** The name of something that opens its own page: as tall as its text, and wide enough for a finger on a phone. */
export const Opens = ({ to, children }: { to: string; children: ReactNode }) => (
  <GoTo to={to} className="h-auto px-0 text-left whitespace-normal max-md:min-h-control max-md:min-w-control max-md:justify-start">{children}</GoTo>
);
