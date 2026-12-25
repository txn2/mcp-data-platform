import type { NewerVersion } from "@/api/changes";
import { CheckField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import { SavedSince, useIsShown } from "@/pages/automations/parts/SavedSince";
import { toAutomation } from "@/pages/automations/routes";
import { InnerLink } from "../InnerLink";
import type { FormProps, Versions } from "./HandlerSheet";
import { sayCannot } from "./words";

/** Offers to approve the newest version of the automation, where another one runs or none does. `newer` was saved while the form was open. */
export function VersionField({ kind, d, set, versions: { runs, newest }, newer = null, automation, go }: FormProps & { versions: Versions; newer?: NewerVersion | null; automation: string; go: (path: string) => void }) {
  const shown = useIsShown(automation, newer);
  if (runs === newest) return null;
  const until = runs ? `Version ${sayCount(runs)} is used until version ${sayCount(newest)} is approved.` : `${sayCannot({ kind, on_failure: d.onFailure })} until a version is approved.`;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      {newer && <SavedSince id={automation} newer={newer} />}
      <CheckField
        label={`Approve version ${sayCount(newest)}`}
        value={d.approve}
        reason={shown ? undefined : "Its code has not been read yet."}
        onChange={(approve) => set({ approve })}
        help={<>It then runs with your rights, for this and for all handlers of the automation that work on calls. <InnerLink inText to={toAutomation(automation, runs ? "versions" : "source")} go={go}>{runs ? "Show what changed" : "Show the code"}</InnerLink></>}
      />
      {!d.approve && <Note tone={runs ? "plain" : "warn"}>{until}</Note>}
    </div>
  );
}
