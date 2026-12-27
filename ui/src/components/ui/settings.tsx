import * as React from "react";
import { ArrowUpRight, List, TriangleAlert, X } from "lucide-react";

import { Marked } from "@/components/patterns/Marked";
import { SearchInput } from "@/components/patterns/SearchInput";
import { useIsMobile } from "@/hooks/useIsMobile";
import { findSettings, type FoundSetting, type SearchedSetting, type SettingsGroupOf, type SettingsItem } from "@/lib/settings";
import { plural } from "@/lib/values";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { Note } from "./say";
import { SettingsContext, type SectionState } from "./settings-section";

export interface SettingsPageProps {
  groups: SettingsGroupOf[];
  /** The section that is open. */
  current: string;
  onGo: (id: string) => void;
  /** The setting of the open section that a link leads to. */
  wanted?: string;
  /** The cursor is on its way there. */
  onArrived?: () => void;
  /** The section itself: a `SettingsSection`. */
  children: React.ReactNode;
}

const FOCUSABLE = "input:not(:disabled), textarea:not(:disabled), select:not(:disabled), button:not(:disabled), [role=combobox], [tabindex]";

/** Puts the cursor in the setting somebody looked for, or on the section's title. Says whether it was there. */
function aimAt(box: HTMLElement | null, setting: string | undefined) {
  const at = setting === undefined ? box?.querySelector<HTMLElement>("[data-settings-title]") : box?.querySelector<HTMLElement>(`[data-setting="${CSS.escape(setting)}"]`);
  if (!at) return false;
  const to = setting === undefined ? at : (at.querySelector<HTMLElement>(FOCUSABLE) ?? at);
  to.focus();
  at.scrollIntoView({ block: setting === undefined ? "nearest" : "center" });
  return true;
}

interface Aim {
  id: string;
  setting?: SearchedSetting;
}

/**
 * Takes the cursor to what somebody looked for, once it is there: a section
 * that is still loading has no such setting yet. One that is not on the page
 * until something is chosen gets its way said instead.
 */
function useAim(box: React.RefObject<HTMLDivElement | null>, current: string, open: boolean) {
  const [aim, setAim] = React.useState<Aim | null>(null);
  const [way, setWay] = React.useState<{ id: string; setting: SearchedSetting } | null>(null);
  React.useEffect(() => {
    if (!aim || aim.id !== current || !box.current) return;
    const el = box.current;
    const { id, setting } = aim;
    const look = () => {
      if (aimAt(el, setting?.id)) setAim(null);
      else if (setting?.way && el.querySelector("[data-ready]")) {
        setWay({ id, setting });
        setAim({ id });
      }
    };
    look();
    const seen = new MutationObserver(look);
    seen.observe(el, { childList: true, subtree: true });
    return () => seen.disconnect();
  }, [aim, current, open, box]);
  const take = (to: Aim | null) => {
    setWay(null);
    if (to) setAim(to);
  };
  return [way?.id === current ? way.setting : null, take] as const;
}

/** Keeps the open section in view in the list, which is longer than most windows. Only the list moves. */
function useInList(list: React.RefObject<HTMLDivElement | null>, when: string) {
  React.useEffect(() => {
    const box = list.current?.querySelector("[data-scrolls]");
    const here = box?.querySelector("[aria-current]")?.getBoundingClientRect();
    if (!box || !here) return;
    const { top, bottom } = box.getBoundingClientRect();
    const end = Math.min(bottom, window.innerHeight);
    if (here.top < top || here.bottom > end) box.scrollTop += (here.top + here.bottom - top - end) / 2;
  }, [list, when]);
}

const troubledIn = (groups: SettingsGroupOf[]) => groups.flatMap((g) => g.items).filter((i) => i.trouble).length;

const Warned = ({ className, children }: { className?: string; children: React.ReactNode }) => (
  <span className={cn("text-warn", className)}><TriangleAlert aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />{children}</span>
);

/**
 * All settings: a list of sections that can be searched for one setting, and
 * the section that is open. On a phone the list opens over the section.
 */
export function SettingsPage({ groups, current, onGo, wanted, onArrived, children }: SettingsPageProps) {
  const narrow = useIsMobile();
  const [open, setOpen] = React.useState(false);
  const [section, setSection] = React.useState<SectionState | null>(null);
  const box = React.useRef<HTMLDivElement>(null);
  const list = React.useRef<HTMLDivElement>(null);
  const button = React.useRef<HTMLButtonElement>(null);
  const [way, aim] = useAim(box, current, open);

  const arrive = (item: SettingsItem, setting?: SearchedSetting) => {
    setOpen(false);
    aim(item.elsewhere ? null : { id: item.id, setting });
    if (item.id !== current) onGo(item.id);
  };
  const go = (item: SettingsItem, setting?: SearchedSetting) => {
    if (item.id !== current && section) section.ask(item.label, () => arrive(item, setting));
    else arrive(item, setting);
  };
  React.useEffect(() => {
    if (!wanted) return;
    const setting = groups.flatMap((g) => g.items).find((i) => i.id === current)?.settings?.find((s) => s.id === wanted);
    if (setting) aim({ id: current, setting });
    onArrived?.();
    // Once for each link that is followed.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [wanted, current]);
  React.useEffect(() => {
    if (open) list.current?.querySelector("input")?.focus();
  }, [open]);
  useInList(list, `${current} ${troubledIn(groups)}`);
  const close = () => {
    setOpen(false);
    button.current?.focus();
  };

  return (
    <SettingsContext.Provider value={setSection}>
      <div data-slot="settings-page" className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 md:grid-cols-[13rem_minmax(0,1fr)] md:gap-6">
        {narrow && <AllSettings ref={button} open={open} troubled={troubledIn(groups)} onPress={() => setOpen(!open)} />}
        {(!narrow || open) && <Sections ref={list} groups={groups} current={current} unsaved={Boolean(section?.unsaved)} onGo={go} onClose={close} />}
        {/* Kept while the list covers it on a phone: what was typed stays. */}
        <div ref={box} hidden={narrow && open} className="min-w-0">
          {way && <Note title={way.label} className="mb-4">{way.way}</Note>}
          {children}
        </div>
      </div>
    </SettingsContext.Provider>
  );
}

function AllSettings({ ref, open, troubled, onPress }: { ref: React.Ref<HTMLButtonElement>; open: boolean; troubled: number; onPress: () => void }) {
  return (
    <Button ref={ref} type="button" variant="outline" className="w-full justify-between" aria-expanded={open} onClick={onPress}>
      <span>
        {open ? "Close list" : "All settings"}
        {!open && troubled > 0 && <Warned className="ml-2">{troubled} {troubled === 1 ? "needs" : "need"} attention</Warned>}
      </span>
      {open ? <X aria-hidden /> : <List aria-hidden />}
    </Button>
  );
}

interface SectionsProps {
  groups: SettingsGroupOf[];
  current: string;
  unsaved: boolean;
  onGo: (item: SettingsItem, setting?: SearchedSetting) => void;
  onClose: () => void;
}

/** The arrow keys move through the box and the list below it. */
function step(e: React.KeyboardEvent<HTMLElement>, by: number) {
  const all = [...e.currentTarget.querySelectorAll<HTMLElement>("input, [data-section]")];
  all[all.indexOf(e.target as HTMLElement) + by]?.focus();
  e.preventDefault();
}

function Sections({ ref, groups, current, unsaved, onGo, onClose }: SectionsProps & { ref: React.Ref<HTMLDivElement> }) {
  const [text, setText] = React.useState("");
  const found = text.trim() ? findSettings(groups, text) : null;
  const pick = (f: FoundSetting) => {
    setText("");
    onGo(f.item, f.setting);
  };
  const keys = (e: React.KeyboardEvent<HTMLElement>) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") step(e, e.key === "ArrowDown" ? 1 : -1);
    else if (e.key === "Escape") (text ? () => setText("") : onClose)();
    else if (e.key === "Enter" && e.target instanceof HTMLInputElement && found?.[0]) {
      e.preventDefault();
      pick(found[0]);
    }
  };
  return (
    <nav ref={ref} aria-label="Settings" onKeyDown={keys} className="flex min-w-0 flex-col gap-2 md:sticky md:top-0 md:max-h-[calc(100dvh-9.5rem)] md:rounded-lg md:border md:bg-card md:p-2">
      <SearchInput type="search" aria-label="Search settings" placeholder="Search settings" value={text} onChange={(e) => setText(e.target.value)} />
      {/* The list scrolls by itself, so that the search never covers a section. */}
      <div data-scrolls className="grid min-h-0 grid-cols-[minmax(0,1fr)] content-start gap-2 md:overflow-y-auto">
        {found ? <Found found={found} text={text} onPick={pick} onAll={() => setText("")} /> : groups.map((g) => (
          <div key={g.title} role="group" aria-label={g.title}>
            <div className="px-2 py-1 text-xs text-muted-foreground">{g.title}</div>
            {g.items.map((item) => <Row key={item.id} item={item} here={item.id === current} unsaved={unsaved && item.id === current} onGo={() => onGo(item)} />)}
          </div>
        ))}
      </div>
    </nav>
  );
}

const ROW = "relative h-auto min-h-control w-full flex-col items-start justify-center gap-0 px-2 py-1 text-left font-normal whitespace-normal md:min-h-7.5";

function Row({ item, here, unsaved, onGo }: { item: SettingsItem; here: boolean; unsaved: boolean; onGo: () => void }) {
  return (
    <Button type="button" role="link" variant="ghost" data-section aria-current={here ? "page" : undefined} onClick={onGo} title={item.trouble} className={cn(ROW, item.trouble && "pr-7", here && "bg-selected font-medium hover:bg-selected")}>
      <span className="wrap-anywhere">
        {item.label}
        {item.elsewhere && <ArrowUpRight aria-hidden className="ml-1 inline size-3.5" />}
        {unsaved && <span className="ml-1.5 text-xs font-normal text-muted-foreground">not saved</span>}
      </span>
      {item.trouble && <><TriangleAlert aria-hidden className="absolute top-1/2 right-2 size-3.5! -translate-y-1/2 text-warn" /><span className="sr-only">, {item.trouble}</span></>}
    </Button>
  );
}

function Found({ found, text, onPick, onAll }: { found: FoundSetting[]; text: string; onPick: (f: FoundSetting) => void; onAll: () => void }) {
  return (
    <div>
      <div role="status" className="px-2 py-1 text-xs text-muted-foreground wrap-anywhere">
        {found.length ? `${plural(found.length, "setting", "settings")} found` : `No settings match “${text.trim().slice(0, 60)}”.`}
      </div>
      {found.length === 0 && <Button type="button" variant="link" className="px-2" onClick={onAll}>Show all</Button>}
      {found.map((f) => (
        <Button key={`${f.item.id}/${f.setting?.id ?? ""}`} type="button" role="link" variant="ghost" data-section className={ROW} onClick={() => onPick(f)}>
          <span className="wrap-anywhere"><Marked text={f.setting?.label ?? f.item.label} find={text} /></span>
          {f.setting && <span className="text-xs text-muted-foreground">{f.item.label}</span>}
        </Button>
      ))}
    </div>
  );
}
