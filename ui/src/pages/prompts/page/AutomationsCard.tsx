import { Workflow } from "lucide-react";

import type { PromptDetail } from "@/api/prompts/types";
import { SectionCard } from "@/components/patterns/SectionCard";
import { KindPicture } from "@/components/ui/values";
import { entityHref } from "@/lib/entityRefs";
import { plural } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few } from "@/pages/connections/parts";
import type { Navigate } from "../parts/words";

type Used = PromptDetail["automations"][number];

function sayTimes({ schedules }: Used): string {
  if (schedules.length === 0) return "Not on a schedule";
  return schedules.map(({ cron, text }) => text || cron).join(". ");
}

/** The automations that the text of the prompt names. */
export function AutomationsCard({ automations, hidden = 0, onNavigate }: { automations: Used[]; /** How many the reader cannot open. */ hidden?: number; onNavigate: Navigate }) {
  if (automations.length + hidden === 0) return null;
  const items = automations.map((a, i) => ({ ...a, key: a.id ?? `missing-${i}` }));
  return (
    <SectionCard title="Automations used">
      <Few items={items} few={5} label="Automations used" idOf={(a) => a.key}>
        {(a) => (
          <li className="flex items-start gap-2.5 border-b py-2.5 last:border-b-0">
            <KindPicture icon={Workflow} />
            <div className="grid min-w-0 gap-0.5">
              {a.missing || !a.id
                ? <><span className="font-medium">Deleted automation</span><span className="text-muted-foreground">This automation no longer exists.</span></>
                : <><InnerLink to={entityHref("script", a.id) ?? "/automations"} go={onNavigate} className="justify-self-start">{a.name}</InnerLink><span className="text-muted-foreground">{sayTimes(a)}</span></>}
            </div>
          </li>
        )}
      </Few>
      {hidden > 0 && <p className="pt-2 text-muted-foreground">{plural(hidden, "automation")} you do not have access to</p>}
    </SectionCard>
  );
}
