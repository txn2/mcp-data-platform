import { useState } from "react";
import { EnvironmentField, LAST, useHandlerEnvironments, useLastEnvironment } from "./HandlerEnvironment";
import { useScriptEventSummary } from "@/api/portal/hooks/scripts";
import type { ScriptEventSummary } from "@/api/portal/hooks/scripts";
import { useSaveHandler, useSetHandlerEnabled, type HandlerDetail } from "@/api/portal/hooks/scriptHandlers";
import { CodeText, asSentence } from "@/components/patterns/CodeText";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { formatWhen } from "./runFormat";

// WebhookHandler is one of a script's webhook handlers (#2332, #2434): each
// event the source stores enqueues one run, with trigger event, reading the
// event as run.event. It also says how the script's event runs stand: how
// many wait, and how many events were skipped because as many runs as the
// deployment allows were already waiting.
export function WebhookHandler({ scriptId, handler }: { scriptId: string; handler: HandlerDetail }) {
  const setEnabled = useSetHandlerEnabled(handler.handler);
  const summary = useScriptEventSummary(scriptId, true);
  const source = String(handler.event_source ?? "");
  return (
    <div className="space-y-3 text-sm">
      <p>
        Each event <span className="font-mono">{source}</span> stores runs this script once, with the event as
        run.event.
      </p>
      {summary.data && <EventSummaryFacts summary={summary.data} />}
      <MoveWebhook scriptId={scriptId} handler={handler} />
      <Button
        size="sm"
        variant="outline"
        disabled={setEnabled.isPending}
        onClick={() => setEnabled.mutate(!handler.enabled)}
      >
        {handler.enabled ? "Turn off" : "Turn on"}
      </Button>
      {setEnabled.error && (
        <Alert variant="destructive">
          <AlertDescription>{setEnabled.error.message}</AlertDescription>
        </Alert>
      )}
    </div>
  );
}

// MoveWebhook points a webhook handler of an application's script at another
// environment (#3255). The server refuses an environment where the script
// already has a handler for the source, and the refusal is shown as such.
function MoveWebhook({ scriptId, handler }: { scriptId: string; handler: HandlerDetail }) {
  const last = useLastEnvironment();
  const held = String(handler.environment ?? "") === last ? LAST : String(handler.environment ?? "");
  const [environment, setEnvironment] = useState(held);
  const save = useSaveHandler(scriptId, handler.handler);
  if (!last) return null;
  return (
    <div className="space-y-2">
      <EnvironmentField
        id={`webhook-move-${handler.handler}`}
        value={environment}
        invalid={!!save.error}
        disabled={save.isPending}
        onChange={(env) => {
          save.reset();
          setEnvironment(env);
        }}
      />
      {save.error && (
        <Alert variant="destructive">
          <AlertTitle>The handler was not moved</AlertTitle>
          <AlertDescription>
            <p>
              <CodeText text={asSentence(withoutLead(save.error.message))} />
            </p>
          </AlertDescription>
        </Alert>
      )}
      <Button
        size="sm"
        disabled={environment === held || save.isPending}
        onClick={() =>
          // The last environment is named: an empty one would change nothing.
          save.mutate({ kind: "webhook", event_source: handler.event_source, environment: environment || last })
        }
      >
        Save
      </Button>
    </div>
  );
}

/** withoutLead is a refusal without its "the handler was not moved:" lead, which the alert's title says. */
function withoutLead(message: string): string {
  return message.replace(/^the handler was not moved:\s*/i, "");
}

// AddWebhook adds a webhook handler: the source is chosen from the ones the
// caller may run the script for. An administrator may name any source; the
// owner the source of a form they own, which the server enforces. A script
// an application holds has one handler for each source and environment
// (#3255): every source stays a choice, and an environment that already has
// a handler for the chosen source says that choosing it changes that one.
export function AddWebhook({
  scriptId,
  sources,
  held,
  onDone,
}: {
  scriptId: string;
  sources: string[];
  /** held is the script's webhook handlers: each source and the environment it runs in. */
  held: { source: string; environment: string }[];
  onDone: () => void;
}) {
  const envs = useHandlerEnvironments();
  const last = useLastEnvironment();
  const choices = envs.length > 0 ? sources : sources.filter((s) => !held.some((h) => h.source === s));
  const [source, setSource] = useState(choices[0] ?? "");
  const [environment, setEnvironment] = useState("");
  const save = useSaveHandler(scriptId);
  const notes: Record<string, string> = {};
  for (const h of held.filter((x) => x.source === source)) {
    notes[h.environment === last ? LAST : h.environment] = `has a handler for ${source}; choosing it changes that one`;
  }
  return (
    <div className="space-y-3 text-sm">
      <p className="text-muted-foreground">
        Each event the source stores runs this script once, with the event as run.event. A form&apos;s source is
        named form-&lt;endpoint&gt;.
      </p>
      {choices.length === 0 ? (
        <p className="text-muted-foreground">
          {sources.length === 0
            ? "There is no webhook source you may run this script for. An administrator may name any source; you may name the source of a form you own."
            : "This script already runs for every source you may name."}
        </p>
      ) : (
        <div className="space-y-1">
          <Label htmlFor={`webhook-source-${scriptId}`}>Webhook source</Label>
          <select
            id={`webhook-source-${scriptId}`}
            className="h-9 w-full max-w-sm rounded-md border bg-background px-2 text-sm"
            value={source}
            onChange={(e) => setSource(e.target.value)}
          >
            {choices.map((s) => (
              <option key={s} value={s}>
                {s}
              </option>
            ))}
          </select>
        </div>
      )}
      {choices.length > 0 && (
        <EnvironmentField
          id={`webhook-environment-${scriptId}`}
          value={environment}
          notes={notes}
          onChange={setEnvironment}
        />
      )}
      {save.error && (
        <Alert variant="destructive">
          <AlertTitle>The handler was not added</AlertTitle>
          <AlertDescription>
            <p>
              <CodeText text={asSentence(save.error.message)} />
            </p>
          </AlertDescription>
        </Alert>
      )}
      <div className="flex gap-2">
        <Button
          size="sm"
          disabled={!source || save.isPending}
          onClick={() =>
            save.mutate(
              // The last environment is named, so a second handler for the
              // source is never taken for the one already held elsewhere.
              { kind: "webhook", event_source: source, ...(environment || last ? { environment: environment || last } : {}) },
              { onSuccess: onDone },
            )
          }
        >
          Add webhook
        </Button>
        <Button size="sm" variant="ghost" disabled={save.isPending} onClick={onDone}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

// EventSummaryFacts is how a script's event runs stand: how many wait, how
// many events were skipped, and the last event run.
function EventSummaryFacts({ summary }: { summary: ScriptEventSummary }) {
  const skipped =
    summary.skipped_since === 0
      ? `None in the last ${summary.skipped_window_days} days`
      : `${summary.skipped_since} in the last ${summary.skipped_window_days} days, the last ${formatWhen(summary.last_skipped_at)}; each is a run marked Skipped (backlog)`;
  return (
    <dl className="grid grid-cols-1 gap-x-6 gap-y-1 sm:grid-cols-[12rem_1fr]">
      <dt className="text-muted-foreground">Waiting</dt>
      <dd>
        {summary.pending} event runs, at most {summary.max_queued} for each source
      </dd>
      <dt className="text-muted-foreground">Skipped</dt>
      <dd>{skipped}</dd>
      <dt className="text-muted-foreground">Last event run</dt>
      <dd>{summary.last_event_run ? formatWhen(summary.last_event_run) : "None yet"}</dd>
    </dl>
  );
}
