import { type ReactNode } from "react";
import { CircleCheck, Lock, type LucideIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { GateTitle } from "./Frame";
import { Looked, LookAgainButton } from "./NotYet";
import type { Looking } from "./useLookAgain";

/**
 * What stands in place of a page that a person may not see, inside the portal.
 * Set to the left as soon as there is something in it to fill in or read.
 */
export function Refusal({ icon: Icon = Lock, title, says, left = false, busy, children }: {
  icon?: LucideIcon | null;
  title: ReactNode;
  /** Changes when the card says something else, and brings the cursor to it. */
  says?: string;
  left?: boolean;
  busy?: boolean;
  children?: ReactNode;
}) {
  return (
    <div className="grid w-full grid-cols-[minmax(0,1fr)] justify-items-center md:pt-6">
      <section aria-busy={busy || undefined} className={cn("grid w-full max-w-130 grid-cols-[minmax(0,1fr)] gap-2 rounded-lg border bg-card px-5 py-9 wrap-anywhere", !left && "justify-items-center text-center")}>
        {Icon && <Icon aria-hidden className="size-7 text-muted-foreground" />}
        <GateTitle says={says}>{title}</GateTitle>
        {children}
      </section>
    </div>
  );
}

/** A sentence of a refusal, no wider than is easy to read. */
export function Line({ children }: { children: ReactNode }) {
  return <p className="max-w-[46ch] text-soft-foreground">{children}</p>;
}

/** What the person can do from here. */
export function Ways({ children }: { children: ReactNode }) {
  return <div className="mt-1 flex flex-wrap items-center gap-2">{children}</div>;
}

/** To the start of the portal, from a page that is given no way to navigate. */
export function GoHome() {
  const home = `${import.meta.env.BASE_URL.replace(/\/+$/, "")}/`;
  return <Button asChild><a href={home}>Go to Home</a></Button>;
}

/**
 * An administrator's address, opened by someone else. It says the same for
 * every such address, real or not, so nobody learns which exist.
 */
export function AdministratorsOnly({ onSwitch }: { onSwitch: () => void }) {
  return (
    <Refusal title="Only administrators can open this page">
      <Line>If you followed a link, it was probably meant for someone else. The navigation shows the sections you can open.</Line>
      <Ways>
        <GoHome />
        <Button type="button" variant="ghost" onClick={onSwitch}>Use another account</Button>
      </Ways>
    </Refusal>
  );
}

/** A section that the person's access does not include. */
export function SectionNotYours({ section, email, looking }: { section: string; email?: string; looking: Looking }) {
  if (looking.state === "open") {
    return (
      <Refusal icon={CircleCheck} title={`${section} is open to you now`} says="open">
        <Ways><Button type="button" onClick={looking.enter}>Go on</Button></Ways>
      </Refusal>
    );
  }
  return (
    <Refusal title={`You do not have ${section}`} says="closed">
      <Line>Your access does not include this section.{email && <> You are signed in as {email}.</>}</Line>
      <Line>If you need it, ask an administrator. Then look again here.</Line>
      <Looked looking={looking} />
      <Ways>
        <GoHome />
        <LookAgainButton looking={looking} />
      </Ways>
    </Refusal>
  );
}
