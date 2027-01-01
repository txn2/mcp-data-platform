import { useState } from "react";
import { PaneButton } from "@/components/patterns/PaneButton";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { accountNavItems, ADMIN_PURPOSE, isNavActive, portalNavItems } from "./nav/navItems";
import { ofOneThing } from "./pageTitles";

/** What the page the reader is on is for: the section's one sentence. */
export function aboutOf(route: string): { key: string; name: string; text: string } | undefined {
  if (route === "/admin" || route.startsWith("/admin/")) return { key: "/admin", name: "Administration", text: ADMIN_PURPOSE };
  const item = [...portalNavItems, ...accountNavItems].find((i) => isNavActive(i.path, route));
  return item && { key: item.path, name: item.label, text: item.purpose };
}

const KEY = "about.";

/** It is closed until the reader asks for it with the button in the bar on top, and stays open then. */
function wasOpen(section: string): boolean {
  try {
    return localStorage.getItem(KEY + section) === "true";
  } catch {
    return false;
  }
}

/** useAbout is whether the sentence about each section is open. A section that was closed stays closed. */
export function useAbout(route: string) {
  const about = aboutOf(route);
  const [chosen, setChosen] = useState<Record<string, boolean>>({});
  if (!about) return undefined;
  // On a page of one thing it waits to be asked for: the thing comes first.
  const open = chosen[about.key] ?? (!ofOneThing(route) && wasOpen(about.key));
  const onToggle = () => {
    setChosen((was) => ({ ...was, [about.key]: !open }));
    try {
      localStorage.setItem(KEY + about.key, String(!open));
    } catch {
      // Storage is blocked: it lasts as long as the page.
    }
  };
  return { ...about, open, onToggle };
}

/**
 * The top of a page: its name, the way to the list beside it when that is
 * hidden, and what the section is for. A page of one thing draws the thing's
 * own name, so its kind is only read out here; a page that draws its whole
 * heading gives no title.
 */
export function PageHeading({ title, quiet = false, row = false, about }: {
  title?: string;
  /** The page draws the name of its one thing, so this one is read out only. */
  quiet?: boolean;
  /** The page has no row for the button that opens the side pane, so it gets one here. */
  row?: boolean;
  about?: ReturnType<typeof useAbout>;
}) {
  const shown = quiet ? undefined : title;
  return (
    <>
      {quiet && title && <h1 className="sr-only">{title}</h1>}
      {(shown || row) && <NameRow title={shown} />}
      {about?.open && <About name={about.name} text={about.text} onToggle={about.onToggle} />}
    </>
  );
}

function NameRow({ title }: { title?: string }) {
  return (
    <div className={cn("mb-3 flex min-h-8 flex-wrap items-center gap-2", !title && "max-md:hidden")}>
      {title && <h1 className="min-w-0 flex-1 text-lg font-semibold wrap-anywhere">{title}</h1>}
      <PaneButton claims={false} />
    </div>
  );
}

function About({ name, text, onToggle }: { name: string; text: string; onToggle: () => void }) {
  return (
    <div role="note" data-testid="about-this-page" className="mb-3.5 flex max-w-180 [main:has([data-fills-page])_&]:m-3 items-center gap-2.5 rounded-md bg-selected px-3 py-2">
      <span className="min-w-0 flex-1"><b className="font-semibold">{name}.</b> {text}</span>
      <Button type="button" variant="link" className="px-0" onClick={onToggle}>Hide</Button>
    </div>
  );
}
