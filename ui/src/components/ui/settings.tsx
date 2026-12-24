import * as React from "react";
import { ArrowUpRight, List, TriangleAlert, X } from "lucide-react";

import { Marked } from "@/components/patterns/Marked";
import { SearchInput } from "@/components/patterns/SearchInput";
import { useIsMobile } from "@/hooks/useIsMobile";
import { findSettings, type FoundSetting, type SettingsGroupOf, type SettingsItem } from "@/lib/settings";
import { plural } from "@/lib/values";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { SettingsContext, type SectionState } from "./settings-section";

export interface SettingsPageProps {
  groups: SettingsGroupOf[];
  /** The section that is open. */
  current: string;
  onGo: (id: string) => void;
  /** The section itself: a `SettingsSection`. */
  children: React.ReactNode;
}

const FOCUSABLE = "input:not(:disabled), textarea:not(:disabled), select:not(:disabled), button:not(:disabled), [role=combobox], [tabindex]";

/** Puts the cursor in the setting somebody looked for, or on the section's title. */
function aimAt(box: HTMLElement | null, setting: string | undefined) {
  const at = setting === undefined ? box?.querySelector<HTMLElement>("[data-settings-title]") : box?.querySelector<HTMLElement>(`[data-setting="${CSS.escape(setting)}"]`);
  if (!at) return false;
  const to = setting === undefined ? at : (at.querySelector<HTMLElement>(FOCUSABLE) ?? at);
  to.focus();
  at.scrollIntoView({ block: setting === undefined ? "nearest" : "center" });
  return true;
}

/**
 * All settings: a list of sections that can be searched for one setting, and
 * the section that is open. On a phone the list opens over the section.
 */
export function SettingsPage({ groups, current, onGo, children }: SettingsPageProps) {
  const narrow = useIsMobile();
  const [open, setOpen] = React.useState(false);
  const [section, setSection] = React.useState<SectionState | null>(null);
  const [aim, setAim] = React.useState<{ id: string; setting?: string } | null>(null);
  const box = React.useRef<HTMLDivElement>(null);
  const list = React.useRef<HTMLDivElement>(null);
  const button = React.useRef<HTMLButtonElement>(null);

  // A section that is still loading has no such setting yet: it is looked for
  // again each time something is drawn, until it is there.
  React.useEffect(() => {
    if (!aim || aim.id !== current || !box.current) return;
    const el = box.current;
    if (aimAt(el, aim.setting)) return setAim(null);
    const seen = new MutationObserver(() => {
      if (aimAt(el, aim.setting)) setAim(null);
    });
    seen.observe(el, { childList: true, subtree: true });
    return () => seen.disconnect();
  }, [aim, current, open]);

  const arrive = (item: SettingsItem, setting?: string) => {
    setOpen(false);
    if (!item.elsewhere) setAim({ id: item.id, setting });
    if (item.id !== current) onGo(item.id);
  };
  const go = (item: SettingsItem, setting?: string) => {
    if (item.id !== current && section) section.ask(item.label, () => arrive(item, setting));
    else arrive(item, setting);
  };
  const flip = () => setOpen(!open);
  React.useEffect(() => {
    if (open) list.current?.querySelector("input")?.focus();
  }, [open]);

  const nav = <Sections ref={list} groups={groups} current={current} unsaved={Boolean(section?.unsaved)} onGo={go} onClose={() => { setOpen(false); button.current?.focus(); }} />;
  return (
    <SettingsContext.Provider value={setSection}>
      <div data-slot="settings-page" className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 md:grid-cols-[13rem_minmax(0,1fr)] md:gap-6">
        {narrow && (
          <Button ref={button} type="button" variant="outline" className="w-full justify-between" aria-expanded={open} onClick={flip}>
            {open ? "Close the list" : "All settings"}
            {open ? <X aria-hidden /> : <List aria-hidden />}
          </Button>
        )}
        {(!narrow || open) && nav}
        {/* Kept while the list covers it on a phone: what was typed stays. */}
        <div ref={box} hidden={narrow && open} className="min-w-0 max-w-160">{children}</div>
      </div>
    </SettingsContext.Provider>
  );
}

interface SectionsProps {
  groups: SettingsGroupOf[];
  current: string;
  unsaved: boolean;
  onGo: (item: SettingsItem, setting?: string) => void;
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
    onGo(f.item, f.setting?.id);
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
    <nav ref={ref} aria-label="Settings" onKeyDown={keys} className="grid grid-cols-[minmax(0,1fr)] content-start gap-2 md:sticky md:top-0 md:max-h-dvh md:overflow-y-auto md:p-1">
      <SearchInput type="search" aria-label="Find a setting" placeholder="Find a setting" value={text} onChange={(e) => setText(e.target.value)} />
      {found ? <Found found={found} text={text} onPick={pick} onAll={() => setText("")} /> : groups.map((g) => (
        <div key={g.title} role="group" aria-label={g.title}>
          <div className="px-2 py-1 text-xs text-muted-foreground">{g.title}</div>
          {g.items.map((item) => <Row key={item.id} item={item} here={item.id === current} unsaved={unsaved && item.id === current} onGo={() => onGo(item)} />)}
        </div>
      ))}
    </nav>
  );
}

const ROW = "h-auto min-h-control w-full flex-col items-start justify-center gap-0 px-2 py-1 text-left font-normal whitespace-normal md:min-h-7.5";

function Row({ item, here, unsaved, onGo }: { item: SettingsItem; here: boolean; unsaved: boolean; onGo: () => void }) {
  return (
    <Button type="button" role="link" variant="ghost" data-section aria-current={here ? "page" : undefined} onClick={onGo} className={cn(ROW, here && "bg-selected font-medium hover:bg-selected")}>
      <span className="wrap-anywhere">
        {item.label}
        {item.elsewhere && <ArrowUpRight aria-hidden className="ml-1 inline size-3.5" />}
        {unsaved && <span className="ml-1.5 text-xs font-normal text-muted-foreground">not saved</span>}
      </span>
      {item.trouble && <span className="text-xs font-normal text-warn"><TriangleAlert aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />{item.trouble}</span>}
    </Button>
  );
}

function Found({ found, text, onPick, onAll }: { found: FoundSetting[]; text: string; onPick: (f: FoundSetting) => void; onAll: () => void }) {
  return (
    <div>
      <div role="status" className="px-2 py-1 text-xs text-muted-foreground wrap-anywhere">
        {found.length ? `${plural(found.length, "setting", "settings")} found` : `Nothing is called “${text.trim().slice(0, 60)}”.`}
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
