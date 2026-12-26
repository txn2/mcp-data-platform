import { Building2, ChevronDown, Globe, Lock, type LucideIcon } from "lucide-react";

import type { Share } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Note } from "@/components/ui/say";
import { KindPicture } from "@/components/ui/values";
import { plural } from "@/lib/values";
import { LinkSettings, type Editing } from "./LinkSettings";
import { MODES, type GeneralMode, type LinkEnd } from "./model";

const ICONS: Record<GeneralMode, LucideIcon> = { none: Lock, authenticated: Building2, public: Globe };

/** A change General access asks for: a mode, when the link ends, the notice on its page. */
export interface LinkChange {
  mode: GeneralMode;
  end?: LinkEnd;
  banner?: string;
  showExpiry?: boolean;
}

interface Props {
  /** What is in force or, for a link that has ended, what it was. */
  mode: GeneralMode;
  link: Share | undefined;
  ended: boolean;
  sentence: string;
  busy: boolean;
  failure: string;
  editing: Editing;
  onEdit: (what: Editing) => void;
  onMode: (mode: GeneralMode) => void;
  onChange: (c: LinkChange) => void;
  onTurnOn: () => void;
}

/**
 * GeneralAccess is who can open the item without being added (#2291), and the
 * settings of the link that lets them, while there is one.
 */
export function GeneralAccess({ mode, link, ended, sentence, busy, failure, editing, onEdit, onMode, onChange, onTurnOn }: Props) {
  return (
    <section aria-labelledby="share-general-label" className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2.5">
      <h3 id="share-general-label" className="text-base font-semibold">General access</h3>
      <div className="flex min-w-0 items-start gap-2.5">
        <KindPicture icon={ICONS[mode]} size="large" />
        <div className="grid min-w-0 justify-items-start">
          <ModeMenu mode={mode} busy={busy} onMode={onMode} />
          <p className="text-xs text-muted-foreground" data-testid="general-sentence">{sentence}</p>
        </div>
      </div>
      {failure && <Note tone="error" title="The setting could not be saved">{failure} Access was not changed.</Note>}
      {link && <div className="min-w-0 md:ml-10"><LinkSettings key={link.id} {...{ link, ended, busy, editing, onEdit, onChange, onTurnOn }} isPublic={mode === "public"} /></div>}
    </section>
  );
}

function ModeMenu({ mode, busy, onMode }: { mode: GeneralMode; busy: boolean; onMode: (m: GeneralMode) => void }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="ghost" className="-ml-3 font-semibold" disabled={busy} aria-label={`General access: ${MODES[mode].label}`}>
          {MODES[mode].label}
          <ChevronDown aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-80 max-w-[calc(100vw-2rem)]">
        <DropdownMenuRadioGroup value={mode} onValueChange={(m) => { if (m !== mode) onMode(m as GeneralMode); }}>
          {(Object.keys(MODES) as GeneralMode[]).map((m) => {
            const Icon = ICONS[m];
            return (
              <DropdownMenuRadioItem key={m} value={m} className="max-md:min-h-11">
                <Icon aria-hidden className="size-4 self-start text-muted-foreground" />
                <span className="min-w-0 flex-1 wrap-anywhere">
                  <span className="block font-medium">{MODES[m].label}</span>
                  <span className="block text-xs text-muted-foreground">{MODES[m].sentence}</span>
                </span>
              </DropdownMenuRadioItem>
            );
          })}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** WiderLinks warns of links from posts and earlier versions that let in more people than General access says. */
export function WiderLinks({ open, onShow }: { open: { public: number; authenticated: number }; onShow: () => void }) {
  if (open.public + open.authenticated === 0) return null;
  const lets = (n: number) => `${plural(n, "other link lets", "other links let")}`;
  return (
    <Note tone="warn">
      {open.public > 0 && `${lets(open.public)} anyone in without signing in. `}
      {open.authenticated > 0 && `${lets(open.authenticated)} in anyone who has an account here. `}
      <Button type="button" variant="link" className="h-auto px-0 max-md:min-h-11 max-md:min-w-11" onClick={onShow}>Show</Button>
    </Note>
  );
}
