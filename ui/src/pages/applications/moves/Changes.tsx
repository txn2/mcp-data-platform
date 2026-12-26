import { useState } from "react";
import { Database, Globe, LayoutGrid, Webhook, Zap, type LucideIcon } from "lucide-react";

import type { Move, NextRelease } from "@/api/applications/moves";
import type { NamedMigration, PartChange, PartKind } from "@/api/applications/types";
import { Button } from "@/components/ui/button";
import { nameOfChange, sayVersions } from "../words";

export const KIND_ICON: Record<PartKind, LucideIcon> = { script: Zap, source: Webhook, site: Globe, schema: Database, asset: LayoutGrid };

export interface Line {
  id: string;
  icon: LucideIcon;
  name: string;
  /** What happens with it: "version 10 to 11". */
  what: string;
}

/** "Migration 55, “add delivery notes”" */
export const sayMigration = ({ version, name }: NamedMigration) => `Migration ${version}${name ? `, “${name}”` : ""}`;

export const migrationLines = (migrations: NamedMigration[] | null, what: string): Line[] => (migrations ?? []).map((m) => ({ id: `migration-${m.version}`, icon: Database, name: sayMigration(m), what }));
export const partLines = (parts: PartChange[] | null, more = ""): Line[] => (parts ?? []).map((p) => ({ id: `${p.kind}:${p.id}`, icon: KIND_ICON[p.kind], name: nameOfChange(p), what: `${sayVersions(p)}${more}` }));

/** All that the next release brings, the migrations first. */
export const nextLines = ({ migrations, parts }: Pick<NextRelease, "migrations" | "parts">) => [...migrationLines(migrations, "will be applied"), ...partLines(parts)];
export const moveLines = ({ parts, sites }: Pick<Move, "parts" | "sites">) => [...partLines(parts), ...partLines(sites)];

/** Changes one under the other, the first few of a long list. */
export function ChangeList({ lines, few = 6, label }: { lines: Line[]; few?: number; label: string }) {
  const [all, setAll] = useState(false);
  if (lines.length === 0) return null;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-1">
      <ul aria-label={label} className="w-full divide-y">
        {(all ? lines : lines.slice(0, few)).map(({ id, icon: Icon, name, what }) => (
            <li key={id} className="flex items-baseline gap-2 py-1.5">
              <Icon aria-hidden className="size-4 shrink-0 self-center text-muted-foreground" />
              <span className="min-w-0 flex-1 wrap-anywhere">{name}</span>
              <span className="shrink-0 text-right text-xs text-muted-foreground max-md:max-w-2/5">{what}</span>
            </li>
        ))}
      </ul>
      {lines.length > few && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${lines.length}`}</Button>}
    </div>
  );
}
