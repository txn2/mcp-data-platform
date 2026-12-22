import { useState } from "react";
import { useQueries } from "@tanstack/react-query";
import { TriangleAlert } from "lucide-react";
import { apiFetch } from "@/api/portal/client";
import { useSetEnvironmentRules } from "@/api/portal/hooks/applicationEnvironments";
import type { ApplicationDetail, ApplicationEnvironment } from "@/api/portal/hooks/applications";
import { handlersKey, type HandlerDetail, type ScriptHandlers } from "@/api/portal/hooks/scriptHandlers";
import { WhoMayReleaseField } from "@/components/patterns/WhoMayRelease";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { handlerTarget } from "@/pages/scripts/ScriptHandlers";
import { errorText } from "./applicationFormat";
import { counted, unreleasedScripts } from "./environmentModel";

// An application environment's two rules (#2938): who may release into it,
// and whether it runs only the script versions its release holds.

/** EnvironmentPlace is where an environment stands among its application's. */
export type EnvironmentPlace = "only" | "last" | "other";

/**
 * ruleSentence is an environment's rules as its card reads them. The last of
 * several environments runs what its release holds, never a save; the only
 * one runs each save at once until it is released (#3244).
 */
export function ruleSentence(env: ApplicationEnvironment, place: EnvironmentPlace = "other"): string {
  const who = env.who_may_release === "anyone" ? "Anyone who manages this application may release here." : "Only people may release here.";
  return `${who} ${runsSentence(env, place)}`;
}

function runsSentence(env: ApplicationEnvironment, place: EnvironmentPlace): string {
  if (env.released_only) return "Only the script versions in the release run.";
  if (place === "only") return `While ${env.name} is the only environment, each save runs here at once.`;
  if (place === "last") return "A save runs here once a release holds it.";
  return "Scripts run their newest version, released or not.";
}

/** ReleasedOnlyField is whether an environment runs released versions alone. */
export function ReleasedOnlyField({ checked, onChange }: { checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <fieldset>
      <legend className="mb-2 text-sm font-medium">What runs</legend>
      <label className="flex min-h-11 items-start gap-2 text-sm">
        <input type="checkbox" className="mt-1" checked={checked} onChange={(e) => onChange(e.target.checked)} />
        <span>
          <span className="block font-medium">Run released versions only</span>
          <span className="block text-xs text-muted-foreground">
            A script saved but not released does not run here: not on a schedule, not from an endpoint, not by hand.
          </span>
        </span>
      </label>
    </fieldset>
  );
}

export function EnvironmentSettingsDialog({ detail, env, onClose }: { detail: ApplicationDetail; env: ApplicationEnvironment; onClose: () => void }) {
  const set = useSetEnvironmentRules(detail.application.id);
  const [who, setWho] = useState(env.who_may_release);
  const [released, setReleased] = useState(env.released_only);
  const [failure, setFailure] = useState<string | null>(null);
  const changed = {
    ...(who !== env.who_may_release ? { who_may_release: who } : {}),
    ...(released !== env.released_only ? { released_only: released } : {}),
  };
  const submit = () => {
    setFailure(null);
    if (Object.keys(changed).length === 0) return onClose();
    set.mutate(
      { environment: env.name, ...changed },
      { onSuccess: onClose, onError: (e: unknown) => setFailure(errorText(e, "The settings could not be saved")) },
    );
  };
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{env.name} settings</DialogTitle>
          <DialogDescription>{detail.application.name}</DialogDescription>
        </DialogHeader>
        <div className="space-y-4">
          <WhoMayReleaseField value={who} onChange={setWho} admin />
          <ReleasedOnlyField checked={released} onChange={setReleased} />
          {released && !env.released_only && <HandlersStopping detail={detail} env={env} />}
          {failure && (
            <Alert variant="destructive">
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={set.isPending}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={set.isPending}>
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** The handler kinds an environment runs. */
const IN_ENVIRONMENT = ["endpoint", "schedule", "webhook", "data"];

/** HandlersStopping lists what stops when env runs released versions alone: the handlers of scripts its release holds no version of. */
function HandlersStopping({ detail, env }: { detail: ApplicationDetail; env: ApplicationEnvironment }) {
  const scripts = unreleasedScripts(detail, env);
  const answers = useQueries({
    queries: scripts.map((s) => ({
      queryKey: handlersKey(s.id),
      queryFn: () => apiFetch<ScriptHandlers>(`/scripts/${s.id}/handlers`),
    })),
  });
  const envs = detail.application.environments ?? [];
  const last = envs[envs.length - 1]?.name;
  const runsHere = (h: HandlerDetail) =>
    h.enabled && IN_ENVIRONMENT.includes(h.kind) && (h.kind === "endpoint" || (String(h.environment ?? "") || last) === env.name);
  const stopping = scripts.flatMap((s, i) => (answers[i]?.data?.handlers ?? []).filter(runsHere).map((h) => ({ id: h.handler, text: `${s.name}: ${handlerTarget(h)}` })));
  if (answers.some((a) => a.isError)) {
    return (
      <Alert variant="warning">
        <TriangleAlert aria-hidden />
        <AlertDescription>The release here has no version of {counted(scripts.length, "script")}. Their handlers could not be read; any running here will stop when you save.</AlertDescription>
      </Alert>
    );
  }
  if (stopping.length === 0) return null;
  return (
    <Alert variant="warning" data-testid="handlers-stopping">
      <TriangleAlert aria-hidden />
      <AlertTitle>{counted(stopping.length, "handler")} will stop when you save.</AlertTitle>
      <AlertDescription>
        The release here has no version of their scripts.
        <ul>
          {stopping.map((h) => (
            <li key={h.id}>{h.text}</li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  );
}
