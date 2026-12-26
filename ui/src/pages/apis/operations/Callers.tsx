import { MessageSquare, Webhook, Workflow, type LucideIcon } from "lucide-react";

import type { APICaller } from "@/api/admin/hooks";
import { IN_LINE } from "@/components/ui/in-text";
import { openHere } from "@/components/ui/list-name";
import { KindPicture, When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";

const KINDS: Record<APICaller["kind"], { icon: LucideIcon; at?: string; code: string }> = {
  script: { icon: Workflow, at: "/automations/", code: "Used in its code" },
  endpoint: { icon: Webhook, code: "Called by its automation" },
  prompt: { icon: MessageSquare, at: "/prompts/", code: "Mentioned in its text" },
};

/** Automations, webhooks and prompts that use something, each with how that is known. */
export function Callers({ callers, onNavigate }: { callers: APICaller[]; onNavigate: (path: string) => void }) {
  return (
    <ul className="grid gap-2.5">
      {callers.map((c) => {
        const { icon, at, code } = KINDS[c.kind];
        const to = at && at + encodeURIComponent(c.id);
        return (
          <li key={`${c.kind}:${c.id}:${c.via}:${c.connection ?? ""}`} className="flex items-start gap-2.5">
            <KindPicture icon={icon} />
            <div className="min-w-0 wrap-anywhere">
              {to ? <a href={inBase(to)} onClick={openHere(() => onNavigate(to))} className="font-medium text-link outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:inline-flex max-md:min-h-11 max-md:items-center">{c.name}</a> : <span className="font-medium">{c.name}</span>}
              <div className="text-muted-foreground">
                {c.via === "run" ? <>Called this operation{c.last_seen_at && <>, last <When at={c.last_seen_at} className={IN_LINE} /></>}</> : code}
                {c.connection && <>, on <code className="font-mono text-code">{c.connection}</code></>}
              </div>
            </div>
          </li>
        );
      })}
    </ul>
  );
}
