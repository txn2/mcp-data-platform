import { useState } from "react";
import { PanelLeft } from "lucide-react";
import { useIsMobile } from "@/hooks/useIsMobile";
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

/** Open the first time a section is visited, so it is read once; on a phone it waits to be asked for. */
function wasOpen(section: string, phone: boolean): boolean {
  try {
    const kept = localStorage.getItem(KEY + section);
    return kept === null ? !phone : kept === "true";
  } catch {
    return !phone;
  }
}

/** useAbout is whether the sentence about each section is open. A section that was closed stays closed. */
export function useAbout(route: string) {
  const phone = useIsMobile();
  const about = aboutOf(route);
  const [chosen, setChosen] = useState<Record<string, boolean>>({});
  if (!about) return undefined;
  // On a page of one thing it waits to be asked for: the thing comes first.
  const open = chosen[about.key] ?? (!ofOneThing(route) && wasOpen(about.key, phone));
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
export function PageHeading({ title, quiet = false, beside, about }: {
  title?: string;
  /** The page draws the name of its one thing, so this one is read out only. */
  quiet?: boolean;
  /** The panel of this section, when it is hidden. */
  beside?: { label: string; onOpen: () => void };
  about?: ReturnType<typeof useAbout>;
}) {
  const shown = quiet ? undefined : title;
  return (
    <>
      {quiet && title && <h1 className="sr-only">{title}</h1>}
      {(shown || beside) && <NameRow title={shown} beside={beside} />}
      {about?.open && <About name={about.name} text={about.text} onToggle={about.onToggle} />}
    </>
  );
}

function NameRow({ title, beside }: { title?: string; beside?: { label: string; onOpen: () => void } }) {
  return (
    <div className={cn("mb-3 flex flex-wrap items-center gap-2", !title && "max-md:hidden")}>
      {title && <h1 className="min-w-0 flex-1 text-xl font-semibold wrap-anywhere">{title}</h1>}
      {beside && <Button type="button" variant="outline" className="max-md:hidden" onClick={beside.onOpen}><PanelLeft aria-hidden />{beside.label}</Button>}
    </div>
  );
}

function About({ name, text, onToggle }: { name: string; text: string; onToggle: () => void }) {
  return (
    <div role="note" data-testid="about-this-page" className="mb-3.5 flex max-w-180 items-center gap-2.5 rounded-md bg-selected px-3 py-2">
      <span className="min-w-0 flex-1"><b className="font-semibold">{name}.</b> {text}</span>
      <Button type="button" variant="link" className="px-0" onClick={onToggle}>Hide</Button>
    </div>
  );
}
