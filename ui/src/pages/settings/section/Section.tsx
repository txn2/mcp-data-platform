import type { ReactNode } from "react";

import { Card } from "@/components/ui/card";
import { SettingsSection, type SettingsSectionProps } from "@/components/ui/settings-section";

interface Shown<T> {
  form: T | undefined;
  section: Omit<SettingsSectionProps, "title" | "children">;
}

interface SectionProps<T> extends Pick<SettingsSectionProps, "title" | "about" | "works" | "actions" | "trouble"> {
  of: Shown<T>;
  side?: ReactNode;
  /** Something to know before the settings. What just happened to the section comes first. */
  note?: ReactNode;
  /** The settings, once they have been read. */
  children: (form: T) => ReactNode;
}

/** One section of Settings, with everything `useSection` knows of it. */
export function Section<T>({ of: { form, section }, note, side, children, ...rest }: SectionProps<T>) {
  const there = form !== undefined && !section.load;
  return (
    <SettingsSection {...section} {...rest} note={section.note ?? note} side={there ? side : undefined}>
      {there && children(form)}
    </SettingsSection>
  );
}

/** A card beside the settings: what is true now. */
export function Beside({ title, failed, children }: { title: string; /** What could not be read. */ failed?: boolean; children: ReactNode }) {
  return (
    <Card role="region" aria-label={title} className="grid grid-cols-[minmax(0,1fr)] gap-2.5 p-3 md:p-4">
      <h2 className="font-semibold">{title}</h2>
      {failed ? <p>This information could not be loaded. You can still change the settings.</p> : children}
    </Card>
  );
}

export interface Line {
  id: string;
  title: ReactNode;
  text?: ReactNode;
  act?: ReactNode;
}

/** A few things in a card, one under the other. */
export function Lines({ lines, label }: { lines: Line[]; label?: string }) {
  if (lines.length === 0) return null;
  return (
    <ul aria-label={label}>
      {lines.map((l) => (
        <li key={l.id} className="flex items-start justify-between gap-2 border-t py-2 last:pb-0">
          <span className="grid min-w-0 wrap-anywhere">
            <span className={l.text || l.act ? "font-medium" : ""}>{l.title}</span>
            {l.text && <span className="text-xs text-muted-foreground">{l.text}</span>}
          </span>
          {l.act}
        </li>
      ))}
    </ul>
  );
}
