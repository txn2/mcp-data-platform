import { useState } from "react";

import { useSaveAlertSettings, type AlertSettings, type QuietHours } from "@/api/portal/hooks/desktop";
import { useLatest } from "@/lib/useLatest";
import { afterAnswer, useSaves } from "./saves";

export type Choice = keyof AlertSettings;

/** What alerts the person. A choice shows at once, and the saved one comes back when it could not be saved. */
export function useAlertChoices(settings: AlertSettings) {
  const save = useSaveAlertSettings();
  const { saves, run } = useSaves();
  const [wanted, setWanted] = useState<Partial<AlertSettings>>({});
  const now = { ...settings, ...wanted };
  const stored = useLatest(settings);

  const put = <C extends Choice>(what: C, value: AlertSettings[C], word?: (saved: AlertSettings[C]) => string) => {
    setWanted((w) => ({ ...w, [what]: value }));
    // A newer choice of the same thing stays.
    const settled = () => setWanted(({ [what]: asked, ...others }) => (asked === value || asked === undefined ? others : { ...others, [what]: asked }) as Partial<AlertSettings>);
    run(what, save.mutateAsync({ [what]: value }).finally(() => afterAnswer(settled)), () => word?.(stored.current[what]));
  };
  const quiet = (change: Partial<QuietHours>) => put("quiet", { ...now.quiet, ...change });
  return { now, saves, put, quiet };
}
