import { useMemo } from "react";

import type { Recipients } from "@/api/admin/hooks/settingSections";
import { sameValue } from "@/lib/detail";
import type { Risk } from "@/lib/settings";
import type { SectionPlan } from "./meet";
import { isNobody, useRecipientsField } from "./recipients";
import { useSection } from "./useSection";

/** The question before an alert is saved that tells nobody. */
export const nobodyRisk = (was: { recipients: Recipients }, now: { recipients: Recipients }, text: string): Risk[] =>
  isNobody(now.recipients) && !isNobody(was.recipients) ? [{ title: "Save without any recipients?", text, act: "Save it anyway" }] : [];

interface Who {
  label: string;
  value: Recipients;
  onChange: (value: Recipients) => void;
}

/** A section that tells people something: its own settings, and who is told (#3503). */
export function useAlert<S extends object, T extends { recipients: Recipients }, F = object>(plan: SectionPlan<S, T, F>) {
  const told = useRecipientsField<T>();
  const fields = useMemo(() => [...plan.fields, told], [plan.fields, told]);
  const s = useSection<S, T, F>({ ...plan, fields });
  const [now, before] = [s.form?.recipients, s.was?.recipients];
  return {
    ...s,
    /** Nobody is told now, by what is saved and by what is typed. */
    nobody: now !== undefined && before !== undefined && isNobody(now) && isNobody(before),
    /** For `WhoIsTold`, once the section is there. */
    who: () => ({ setting: s.setting("recipients"), field: s.on("recipients" as keyof T & string) as unknown as Who }),
    /** For `ToldNow`. */
    toldNow: { id: s.id, to: now, changed: !sameValue(now, before), dirty: s.dirty, still: Boolean(s.section.still), owner: s.view?.also_told },
  };
}
