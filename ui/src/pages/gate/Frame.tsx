import { createContext, useContext, useEffect, useRef, type ReactNode } from "react";
import { LoaderCircle } from "lucide-react";

import { cn } from "@/lib/utils";
import { useOwnHeading } from "@/lib/pageHeading";
import type { GateBrand } from "./useGateBrand";

/**
 * Whether a gate is drawn inside another page, as the gallery does: a page has
 * one main part and one title of the first level.
 */
export const InsideAPage = createContext(false);

/** The title of a card, which is the main heading of its page. The cursor goes to it when what the card says changes. */
export function GateTitle({ children, says }: { children: ReactNode; /** Changes when the card says something else. */ says?: string }) {
  const inside = useContext(InsideAPage);
  useOwnHeading();
  const at = useRef<HTMLHeadingElement>(null);
  const was = useRef(says);
  useEffect(() => {
    if (was.current === says) return;
    was.current = says;
    at.current?.focus();
  }, [says]);
  const Title = inside ? "h4" : "h1";
  return <Title ref={at} tabIndex={-1} className="text-lg font-semibold wrap-anywhere outline-none">{children}</Title>;
}

/**
 * The page a person sees before they are in: whose portal it is, one card, and
 * where to get help. The server's own pages (internal/pageframe) look the same.
 */
export function Frame({ brand, help, children }: { brand: GateBrand; /** An address to write to, where the deployment names one. */ help?: string; children: ReactNode }) {
  const inside = useContext(InsideAPage);
  const Main = inside ? "div" : "main";
  return (
    <div className={cn("grid w-full grid-cols-[minmax(0,1fr)] grid-rows-[max-content_1fr_max-content] bg-background text-base leading-normal", !inside && "min-h-dvh")}>
      <header className="flex min-h-14 items-center gap-2.5 border-b bg-card px-4 py-2 md:px-5">
        <img src={brand.logo} alt="" className="max-h-9 max-w-3/5 shrink-0 object-contain" onError={(e) => { e.currentTarget.hidden = true; }} />
        <b className="min-w-0 wrap-anywhere">{brand.name}</b>
      </header>
      <Main className="grid content-start justify-items-center px-3 py-4 md:px-4 md:py-8">{children}</Main>
      {help && (
        <footer className="px-5 pt-4 pb-5 text-center text-sm wrap-anywhere text-muted-foreground">
          Need help? Write to <a className="inline-block py-3 text-link underline underline-offset-2 md:py-1" href={`mailto:${help}`}>{help}</a>
        </footer>
      )}
    </div>
  );
}

export function Card({ children, busy }: { children: ReactNode; busy?: boolean }) {
  return (
    <section aria-busy={busy || undefined} className="grid w-full max-w-120 grid-cols-[minmax(0,1fr)] gap-3 rounded-lg border bg-card px-4 py-4.5 wrap-anywhere md:p-6">
      {children}
    </section>
  );
}

/** The buttons of a card. Each is as wide as the card on a phone. */
export function Buttons({ children }: { children: ReactNode }) {
  return <div className="mt-1 flex flex-wrap items-center gap-2 max-md:*:w-full">{children}</div>;
}

/** A card that waits for an answer. */
export function Waiting({ title, says, children }: { title: string; says: string; children?: ReactNode }) {
  return (
    <Card busy>
      <GateTitle>{title}</GateTitle>
      <p role="status" className="flex items-center gap-2">
        <LoaderCircle aria-hidden className="size-4 shrink-0 animate-spin motion-reduce:animate-none" />
        {says}
      </p>
      {children}
    </Card>
  );
}
