import { useEffect, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { ExternalLink, LogIn, Monitor, Moon, Sun } from "lucide-react";

import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button, IconButton } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Note } from "@/components/ui/say";
import { useIsMobile } from "@/hooks/useIsMobile";
import { printedLine, type LinkEnd } from "@/lib/linkEnd";
import { sayMomentInFull, sayWhen } from "@/lib/values";
import { useResolvedDark, useThemeStore } from "@/stores/theme";
import { cut, firstName, type SharedPage } from "./shared";

const LOOKS = [
  { value: "light", label: "Light", icon: Sun },
  { value: "dark", label: "Dark", icon: Moon },
  { value: "system", label: "Same as this device", icon: Monitor },
] as const;

type Look = (typeof LOOKS)[number]["value"];

/** The page's colors, on its root for the server's part of the page too. */
export function useLook(): [Look, (look: Look) => void] {
  const { theme, setTheme } = useThemeStore();
  const dark = useResolvedDark();
  useEffect(() => {
    const root = document.documentElement;
    root.setAttribute("data-theme", dark ? "dark" : "light");
    root.classList.toggle("dark", dark);
  }, [dark]);
  return [theme, setTheme];
}

/** Where feedback is written: nowhere for a guest, who has no account here. */
export function feedbackWay(page: SharedPage, over: boolean): { label: string; url: string } | null {
  if (page.open) return { label: `Open in ${page.portal}`, url: page.open };
  if (page.signIn && !over) return { label: "Sign in to write feedback", url: page.signIn };
  return null;
}

/** The end of the header the server drew: the way to feedback, and the colors. */
export function HeaderEnd({ page, over, actions = [] }: { page: SharedPage; over: boolean; /** What a phone has in its menu. */ actions?: Action[] }) {
  const [look, setLook] = useLook();
  const phone = useIsMobile();
  const slot = document.getElementById("shared-bar");
  if (!slot) return null;
  const way = feedbackWay(page, over);
  if (phone) {
    const feedback: Action[] = way ? [{ id: "feedback", label: way.label, icon: page.open ? ExternalLink : LogIn, onSelect: () => window.location.assign(way.url) }] : [];
    const choices = { label: "Colors", value: look, options: LOOKS.map(({ value, label }) => ({ value, label })), onChange: (v: string) => setLook(v as Look) };
    return createPortal(<ActionMenu label="More" groups={[[...actions, ...feedback]]} choices={choices} />, slot);
  }
  const Icon = LOOKS.find((l) => l.value === look)!.icon;
  return createPortal(
    <div className="flex items-center gap-2">
      {way && <Button asChild variant="link"><a href={way.url}>{way.label}</a></Button>}
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <IconButton label="Colors of this page" variant="ghost"><Icon aria-hidden /></IconButton>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuRadioGroup value={look} onValueChange={(v) => setLook(v as Look)}>
            {LOOKS.map((l) => (
              <DropdownMenuRadioItem key={l.value} value={l.value}><l.icon aria-hidden />{l.label}</DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>,
    slot,
  );
}

/** A text that is cut until someone asks for all of it. */
export function useFold(text: string, most: number): { shown: string; toggle: (more: string) => ReactNode } {
  const [all, setAll] = useState(false);
  const toggle = (more: string) => text.length > most && (
    <div><Button type="button" variant="link" className="px-0 print:hidden" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : more}</Button></div>
  );
  return { shown: all ? text : cut(text, most), toggle };
}

/** The name of what is shared, and one line about it. */
export function SharedTitle({ page, end, facts, children }: { page: SharedPage; end: LinkEnd; facts: ReactNode[]; children?: ReactNode }) {
  const phone = useIsMobile();
  const { shown, toggle } = useFold(page.name, phone ? 70 : 120);
  const guest = page.guest && !end.over && end.minutes === undefined;
  const line = [
    ...facts,
    <span key="changed">Changed <time dateTime={page.changed} title={sayMomentInFull(new Date(page.changed))}>{sayWhen(new Date(page.changed))}</time></span>,
    guest ? "You read as a guest until you close the browser, 12 hours at most" : end.line,
  ].filter(Boolean);
  return (
    <div className="flex min-w-0 items-start gap-x-5 gap-y-2">
      <div className="min-w-0 flex-1">
        <h1 className="text-xl font-bold wrap-anywhere max-md:text-lg print:hidden">{shown}</h1>
        <h1 className="hidden text-xl font-bold wrap-anywhere print:block">{page.name}</h1>
        {toggle("Show the whole title")}
        <p className="wrap-anywhere text-muted-foreground print:hidden">
          {line.map((l, i) => <span key={i}>{i > 0 && <span aria-hidden className="mx-1.75">·</span>}{l}</span>)}
        </p>
        <p className="hidden text-muted-foreground print:block">{printedLine(page.sharedBy, new Date(page.changed), new Date())}</p>
      </div>
      {children}
    </div>
  );
}

/** What to know before reading: that the link ends, and what its owner wrote. */
export function SharedNotes({ page, end }: { page: SharedPage; end: LinkEnd }) {
  const phone = useIsMobile();
  const { shown, toggle } = useFold(page.notice ?? "", phone ? 90 : 220);
  const who = firstName(page.sharedBy);
  return (
    <>
      <div role="status" className="contents print:hidden">
        {end.minutes !== undefined && (
          <Note tone="warn" className="print:hidden">
            <b>This link ends in {end.minutes === 1 ? "1 minute" : `${end.minutes} minutes`}, at {end.at}.</b> Download what you need, or ask {who} for a new link.
          </Note>
        )}
        {end.over && (
          <Note tone="warn" className="print:hidden">
            <b>This link has ended.</b> You can go on reading what is on the screen. To open it again you need a new link. Ask {who}.
          </Note>
        )}
      </div>
      {page.notice && <Note><span className="whitespace-pre-line">{shown}</span>{toggle("Show the whole notice")}</Note>}
    </>
  );
}
