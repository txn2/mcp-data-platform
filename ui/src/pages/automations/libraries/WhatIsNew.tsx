import type { SaidVersion } from "@/api/automations/versions";
import { When } from "@/components/ui/values";
import { sayCount } from "@/lib/values";
import { Few } from "../parts/Few";
import { inText } from "../words";

/** What each version changed, the newest first. */
export function WhatIsNew({ versions, nameOf, most = 5 }: { versions: SaidVersion[]; nameOf: (email: string) => string; most?: number }) {
  return (
    <Few items={versions} most={most}>
      {(shown) => (
        <ul className="grid gap-2 border-l-2 pl-3">
          {shown.map((v) => (
            <li key={v.version} className="wrap-anywhere">
              <p>{v.change_summary || <span className="text-muted-foreground">No description</span>}</p>
              <p className="text-xs text-muted-foreground">Version {sayCount(v.version)}{v.saved_by ? ` by ${inText(nameOf(v.saved_by))}` : ""}, <When at={v.saved_at} /></p>
            </li>
          ))}
        </ul>
      )}
    </Few>
  );
}
