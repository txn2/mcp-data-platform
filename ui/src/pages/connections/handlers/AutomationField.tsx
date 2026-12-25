import { useState } from "react";
import { Zap } from "lucide-react";

import { useAutomationChoices, type AutomationChoice, type CallHandlerKind } from "@/api/admin/hooks/connectionHandlers";
import { useNames } from "@/api/portal/hooks/names";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import type { PickItem, PickSource } from "@/lib/picker";
import { useDebounced } from "@/lib/useDebounced";
import { HANDLER_KINDS } from "./words";

const fullReason = (s: AutomationChoice, many: string) => (s.full ? `It is used in as many ${many.toLowerCase()} as are possible` : undefined);

/** The choices, those whose code is not written for it last. */
function useItems(kind: CallHandlerKind, scripts: AutomationChoice[], others: AutomationChoice[]) {
  const { one, many } = HANDLER_KINDS[kind];
  const names = useNames([...scripts, ...others].map((s) => s.owner_email));
  const itemOf = (s: AutomationChoice, reason?: string): PickItem => ({
    id: s.id, name: s.display_name || s.name, words: s.name, icon: Zap, reason,
    detail: [s.description, s.owner_email && `By ${names[s.owner_email.toLowerCase()] ?? s.owner_email}`, ...(s.projects ?? [])].filter(Boolean).join(". "),
  });
  return { itemOf, items: [...scripts.map((s) => itemOf(s, fullReason(s, many))), ...others.map((s) => itemOf(s, `It is not written as a ${one}`))] };
}

function useAutomationSource(kind: CallHandlerKind) {
  const [text, setText] = useState("");
  const { data, isPending, isError, refetch } = useAutomationChoices(kind, useDebounced(text, 200));
  const fit = data?.scripts ?? [];
  const { itemOf, items } = useItems(kind, fit, data?.others ?? []);
  const source: PickSource = { word: ["automation", "automations"], placeholder: "Search automations", items, onSearch: setText, loading: isPending, failed: isError, onRetry: () => void refetch() };
  return { source, fit, itemOf, entry: data?.entry ?? HANDLER_KINDS[kind].entry, none: data !== undefined && !text && fit.length === 0 };
}

/** The automation behind a new handler. */
export function AutomationField({ kind, chosen, onChange }: { kind: CallHandlerKind; chosen: AutomationChoice | null; onChange: (automation: AutomationChoice | null) => void }) {
  const { source, fit, itemOf, entry, none } = useAutomationSource(kind);
  const { one } = HANDLER_KINDS[kind];
  return (
    <div className="grid gap-2">
      <PickOneField
        label="Automation"
        required
        missing="Choose an automation."
        help={<>Only an automation that is written as a {one} can be chosen. Its code has the function <code className="font-mono text-code">{entry}</code>.</>}
        source={source}
        known={chosen ? [itemOf(chosen)] : []}
        value={chosen?.id ?? null}
        onChange={(id) => onChange(fit.find((s) => s.id === id) ?? null)}
      />
      {none && <Note title={`No automation is written as a ${one} yet.`}>Ask your assistant to write one.{kind !== "watch" && " A watch can use any automation with the function main()."}</Note>}
    </div>
  );
}
