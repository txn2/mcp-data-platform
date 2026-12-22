import { useState } from "react";
import { HandlerEnvironments, useLastEnvironment } from "./HandlerEnvironment";
import { ChevronRight, Plus, Zap } from "lucide-react";
import type { ScriptContract } from "@/api/portal/hooks/scripts";
import {
  HANDLER_TYPE_LABELS,
  endpointOf,
  isCallHandlerKind,
  scheduleOf,
  useDeleteHandler,
  useSaveHandler,
  useScriptHandlers,
  type DataHandlerDetail,
  type HandlerDetail,
  type HandlerKind,
  type HandlerOffer,
  type ScriptHandlers as Handlers,
} from "@/api/portal/hooks/scriptHandlers";
import type { CallHandlerDetail } from "@/api/portal/hooks/callHandlers";
import { useAuthStore } from "@/stores/auth";
import { CallHandlerForm } from "./callhandlers/CallHandlerForm";
import { CallHandlerPanel } from "./callhandlers/CallHandlerPanel";
import { operationsText } from "./callhandlers/format";
import type { ScriptEndpoint } from "@/api/portal/hooks/scriptEndpoint";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { CodeText, asSentence } from "@/components/patterns/CodeText";
import { EmptyState } from "@/components/patterns/EmptyState";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { cn } from "@/lib/utils";
import { DataHandler, DataHandlerForm, VersionsNotRunAlert, dataTarget } from "./DataHandler";
import { EventsNotRunAlert } from "./EventsNotRun";
import { EndpointEditor, EndpointHandler, SaveWarning } from "./EndpointHandler";
import { FormPublish } from "./endpoints/FormPublish";
import { formatWhen } from "./runFormat";
import { HandlerTypeBadge } from "./HandlerTypeBadge";
import { ScheduleHandler, scheduleHeadline } from "./ScheduleHandler";
import { AddWebhook, WebhookHandler } from "./WebhookHandler";

// ScriptHandlers is the Handlers section of a script's page (#2435): what
// starts the script. Each handler is a row with its type, what it answers to
// and whether it is on; opening a row shows that kind's own controls. Add
// handler offers the kinds the viewer may add, and says why for the ones they
// may not. A script may hold several handlers of each kind.

const KIND_LABELS: Record<HandlerKind, string> = {
  endpoint: "Endpoint",
  schedule: "Schedule",
  webhook: "Webhook",
  data: "Data event",
  policy: "Policy",
  transform: "Transform",
  watch: "Watch",
};

export function ScriptHandlers({ scriptId, contract }: { scriptId: string; contract: ScriptContract }) {
  const { data, isLoading, error } = useScriptHandlers(scriptId, true);
  const [adding, setAdding] = useState<HandlerKind | null>(null);
  // warning is what the last addition's save said beside its outcome (#2556),
  // shown once the form that made it has closed, until the next addition.
  const [warning, setWarning] = useState("");
  const pick = (kind: HandlerKind) => {
    setWarning("");
    setAdding(kind);
  };
  return (
    <HandlerEnvironments.Provider value={environmentsOf(data)}>
      <SectionCard
          title="Handlers"
        action={
          data && (
            <AddHandlerMenu offers={data.add} onPick={pick} disabled={adding !== null} isForm={Boolean(data.endpoint?.is_form)} />
          )
        }
        data-testid="script-handlers"
      >
        <div className="space-y-3">
          {isLoading && <p className="text-sm text-muted-foreground">Loading the handlers...</p>}
          {error && (
            <Alert variant="destructive">
              <AlertDescription>This script&apos;s handlers could not be read.</AlertDescription>
            </Alert>
          )}
          <SaveWarning warning={warning} />
          {data && <HandlerVersionBanner scriptId={scriptId} contract={contract} handlers={data.handlers} />}
          {data && adding && (
            <AddHandler
              key={adding}
              kind={adding}
              scriptId={scriptId}
              contract={contract}
              data={data}
              onDone={(saved) => {
                setWarning(saved?.warning ?? "");
                setAdding(null);
              }}
            />
          )}
          {data && <HandlerList scriptId={scriptId} contract={contract} handlers={data.handlers} adding={adding !== null} />}
        </div>
      </SectionCard>
    </HandlerEnvironments.Provider>
  );
}

// HandlerList is the script's handlers, one row each, or the sentence saying
// nothing starts it, which an addition in progress replaces.
function HandlerList({
  scriptId,
  contract,
  handlers,
  adding,
}: {
  scriptId: string;
  contract: ScriptContract;
  handlers: HandlerDetail[];
  adding: boolean;
}) {
  if (handlers.length === 0) {
    if (adding) return null;
    return (
      <EmptyState icon={Zap}>
        Nothing starts this script but someone running it. Add a handler to run it on a schedule, answer an endpoint,
        or run for each event a webhook source stores or each new version of a file.
      </EmptyState>
    );
  }
  return (
    <ul className="divide-y rounded-md border">
      {handlers.map((h) => (
        <HandlerItem key={h.handler} scriptId={scriptId} contract={contract} handler={h} />
      ))}
    </ul>
  );
}

// AddHandlerMenu offers each kind; one the viewer may not add is shown
// disabled with the reason.
function AddHandlerMenu({
  offers,
  onPick,
  disabled,
  isForm,
}: {
  offers: HandlerOffer[];
  onPick: (kind: HandlerKind) => void;
  disabled: boolean;
  isForm: boolean;
}) {
  if (!offers.some((o) => o.allowed)) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button size="sm" variant="outline" disabled={disabled}>
          <Plus aria-hidden className="size-3.5" />
          Add handler
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-72">
        {offers.map((o) => (
          <DropdownMenuItem key={o.kind} disabled={!o.allowed} onSelect={() => onPick(o.kind)}>
            <div className="flex flex-col gap-0.5">
              <span className="font-medium">{KIND_LABELS[o.kind]}</span>
              <span className="text-xs text-muted-foreground">{o.allowed ? kindHint(o.kind, isForm) : o.reason}</span>
            </div>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function kindHint(kind: HandlerKind, isForm: boolean): string {
  switch (kind) {
    case "endpoint":
      return isForm ? "Publish the form at /forms/<name>" : "Answer HTTP requests at /endpoints/<name>";
    case "schedule":
      return "Run on a cadence";
    case "webhook":
      return "Run for each event a webhook source stores";
    case "data":
      return "Run for each new version of a file";
    case "policy":
      return "Decide whether calls on a connection run";
    case "transform":
      return "Change what calls on a connection return";
    case "watch":
      return "Run after calls on a connection succeed";
  }
}

// AddHandler is the form for the kind being added.
function AddHandler({
  kind,
  scriptId,
  contract,
  data,
  onDone,
}: {
  kind: HandlerKind;
  scriptId: string;
  contract: ScriptContract;
  data: Handlers;
  /** onDone is told the addition ended: what the save answered, or nothing for a cancel. */
  onDone: (saved?: { warning?: string }) => void;
}) {
  const endpoint = newEndpoint(contract, data);
  return (
    <div className="space-y-3 rounded-md border bg-muted/30 p-3" data-testid={`add-${kind}`}>
      <p className="text-sm font-medium">Add {KIND_LABELS[kind].toLowerCase()}</p>
      {/* A form's owner previews it and asks for public access before it is
          published (#2494), so both are offered where its endpoint is added. */}
      {kind === "endpoint" && endpoint.is_form && <FormPublish scriptId={scriptId} />}
      {kind === "endpoint" && <EndpointEditor scriptId={scriptId} endpoint={endpoint} onDone={onDone} />}
      {kind === "schedule" && (
        <ScheduleHandler scriptId={scriptId} contract={contract} schedule={null} onDone={() => onDone()} />
      )}
      {kind === "webhook" && (
        <AddWebhook
          scriptId={scriptId}
          sources={data.sources}
          held={data.handlers
            .filter((h) => h.kind === "webhook")
            .map((h) => ({ source: String(h.event_source ?? ""), environment: String(h.environment ?? "") }))}
          onDone={() => onDone()}
        />
      )}
      {kind === "data" && <DataHandlerForm scriptId={scriptId} onDone={onDone} />}
      {isCallHandlerKind(kind) && (
        <CallHandlerForm
          scriptId={scriptId}
          kind={kind}
          approval={{ latest: contract.version, running: runningVersion(data.handlers) }}
          onDone={() => onDone()}
        />
      )}
    </div>
  );
}

// newEndpoint is an endpoint not added yet, carrying what adding one offers:
// where a page would answer and, on a form, the connections its submissions
// could be stored on.
function newEndpoint(contract: ScriptContract, data: Handlers): ScriptEndpoint {
  return { ...(data.endpoint ?? {}), name: contract.name, bound: false };
}

// HandlerItem is one handler: its type, what it answers to and whether it is
// on, opening onto its kind's controls and its delete.
function HandlerItem({
  scriptId,
  contract,
  handler,
}: {
  scriptId: string;
  contract: ScriptContract;
  handler: HandlerDetail;
}) {
  const [open, setOpen] = useState(false);
  return (
    <li data-testid="handler-row" data-handler={handler.handler}>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="flex w-full min-w-0 flex-wrap items-center gap-2 px-3 py-2 text-left text-sm hover:bg-muted/50"
      >
        <ChevronRight
          aria-hidden
          className={cn("size-3.5 shrink-0 text-muted-foreground transition-transform", open && "rotate-90")}
        />
        <HandlerTypeBadge type={handler.type} />
        <span className="min-w-0 flex-1 truncate">{handlerTarget(handler)}</span>
        <HandlerEnvironmentTag handler={handler} />
        <HandlerState handler={handler} />
      </button>
      <CannotRun handler={handler} />
      {handler.events_not_run && (
        <div className="px-3 pb-3">
          <EventsNotRunAlert notRun={handler.events_not_run} />
        </div>
      )}
      {handler.versions_not_run && !handler.file_deleted && (
        <div className="px-3 pb-3">
          <VersionsNotRunAlert notRun={handler.versions_not_run} />
        </div>
      )}
      {open && (
        <div className="space-y-4 border-t px-3 py-3">
          {handler.enabled && handler.runs_version !== undefined && (
            <p className="text-xs text-muted-foreground">Runs version {String(handler.runs_version)}.</p>
          )}
          <HandlerPanel scriptId={scriptId} contract={contract} handler={handler} />
          {handler.kind !== "integration" && <DeleteHandler handler={handler} />}
        </div>
      )}
    </li>
  );
}

/** RUNS_IN_ENVIRONMENT is the kinds of handler that run in an application environment. */
const RUNS_IN_ENVIRONMENT = new Set<string>(["schedule", "webhook", "data"]);

// HandlerEnvironmentTag names the environment a handler runs in (#3030), so
// the same schedule in dev and in prod reads as two rows; one in the last
// environment is named too (#3255). A handler of a script no application
// holds has none and shows none.
function HandlerEnvironmentTag({ handler }: { handler: HandlerDetail }) {
  const last = useLastEnvironment();
  const env = String(handler.environment ?? "") || (RUNS_IN_ENVIRONMENT.has(handler.kind) ? last : "");
  if (!env) return null;
  return (
    <Badge variant="info" data-testid="handler-environment">
      {env}
    </Badge>
  );
}

/**
 * cannotRun is why a handler that is on starts nothing (#2936), "" when it
 * runs, and "" for a webhook handler whose events, or a data event handler
 * whose versions, already say so (#3193). A deleted file has nothing to start.
 */
function cannotRun(h: HandlerDetail): string {
  const said = h.events_not_run ?? h.versions_not_run;
  return h.enabled && (!said || h.file_deleted) ? String(h.cannot_run ?? "") : "";
}

function HandlerState({ handler }: { handler: HandlerDetail }) {
  if (cannotRun(handler)) return <Badge variant="danger">Cannot run</Badge>;
  return <Badge variant={handler.enabled ? "success" : "muted"}>{handler.enabled ? "On" : "Off"}</Badge>;
}

// CannotRun says, without opening the row, why nothing a handler starts runs
// (#2936), and when a schedule last did.
function CannotRun({ handler }: { handler: HandlerDetail }) {
  const why = cannotRun(handler);
  if (!why) return null;
  const last = handler.kind === "schedule" ? scheduleOf(handler).last_fire_at : undefined;
  return (
    <div className="px-3 pb-3">
      <Alert variant="destructive" data-testid="handler-cannot-run">
        <AlertTitle>{handler.file_deleted ? "Nothing starts this" : `The ${HANDLER_TYPE_LABELS[handler.type].toLowerCase()} cannot run.`}</AlertTitle>
        <AlertDescription>
          <p>
            <CodeText text={asSentence(why)} />
            {last && ` It has not run since ${formatWhen(last)}.`}
          </p>
        </AlertDescription>
      </Alert>
    </div>
  );
}

// handlerTarget is what a handler answers to, in words.
export function handlerTarget(h: HandlerDetail): string {
  if (isCallHandlerKind(h.kind)) return `${String(h.connection ?? "")} · ${operationsText(h as CallHandlerDetail)}`;
  return TARGETS[h.kind]?.(h) ?? "";
}

// TARGETS is what each other kind answers to.
const TARGETS: Partial<Record<HandlerDetail["kind"], (h: HandlerDetail) => string>> = {
  endpoint: (h) => `/endpoints/${String(h.endpoint ?? "")}${String(h.path ?? "")}`,
  schedule: (h) => scheduleHeadline(scheduleOf(h)).replace(/^(Runs|Paused): /, ""),
  webhook: (h) => `Each event of ${String(h.event_source ?? "")}`,
  data: dataTarget,
  integration: (h) => INTEGRATION_LABELS[String(h.operation ?? "")] ?? String(h.operation ?? ""),
};

// INTEGRATION_LABELS name each integration's operation (#2659).
const INTEGRATION_LABELS: Record<string, string> = { site_routing: "Site routing" };

// IntegrationHandler is an operation's script (#2659): chosen, changed and
// cleared in Admin > Settings > Integrations, not here.
function IntegrationHandler() {
  return (
    <p className="text-sm text-muted-foreground">
      An administrator chose this script for the operation. It is changed and cleared in{" "}
      <a className="text-primary underline-offset-4 hover:underline" href="/portal/admin/settings/integrations">
        Admin &gt; Settings &gt; Integrations
      </a>
      , and a version that stops defining its function is not saved.
    </p>
  );
}

function HandlerPanel({
  scriptId,
  contract,
  handler,
}: {
  scriptId: string;
  contract: ScriptContract;
  handler: HandlerDetail;
}) {
  switch (handler.kind) {
    case "endpoint":
      return <EndpointHandler scriptId={scriptId} endpoint={endpointOf(handler)} />;
    case "schedule":
      return <ScheduleHandler scriptId={scriptId} contract={contract} schedule={scheduleOf(handler)} />;
    case "webhook":
      return <WebhookHandler scriptId={scriptId} handler={handler} />;
    case "data":
      return <DataHandler scriptId={scriptId} handler={handler as DataHandlerDetail} />;
    case "policy":
    case "transform":
    case "watch":
      return <CallHandlerPanel handler={handler as CallHandlerDetail} contract={contract} />;
    case "integration":
      return <IntegrationHandler />;
  }
}

// DeleteHandler deletes the handler after a confirmation that says what goes.
function DeleteHandler({ handler }: { handler: HandlerDetail }) {
  const remove = useDeleteHandler(handler.handler);
  const [confirming, setConfirming] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  const label = HANDLER_TYPE_LABELS[handler.type].toLowerCase();
  const submit = async () => {
    setFailure(null);
    try {
      await remove.mutateAsync();
      setConfirming(false);
    } catch (e: unknown) {
      setFailure(e instanceof Error ? e.message : `The ${label} could not be deleted`);
    }
  };
  return (
    <div className="flex justify-end">
      <Button size="sm" variant="ghost" className="text-destructive" onClick={() => setConfirming(true)}>
        Delete {label}
      </Button>
      <ConfirmDialog
        open={confirming}
        onOpenChange={(open) => {
          setConfirming(open);
          if (!open) setFailure(null);
        }}
        title={`Delete this ${label}?`}
        description={WHAT_GOES[handler.kind]?.(handler) ?? ""}
        confirmLabel={`Delete ${label}`}
        destructive
        loading={remove.isPending}
        error={failure}
        onConfirm={submit}
      />
    </div>
  );
}

const STARTED_STAY = "stop starting runs of this script. The runs they already started stay.";

const onCalls = (h: HandlerDetail) => `Calls on ${String(h.connection ?? "")}`;

// WHAT_GOES is what deleting a handler of each kind ends.
const WHAT_GOES: Partial<Record<HandlerDetail["kind"], (h: HandlerDetail) => string>> = {
  endpoint: (h) =>
    `/endpoints/${String(h.endpoint ?? "")} answers nothing from then on, and its failed requests go with it. A form's submissions stay stored.`,
  schedule: () => "The schedule stops firing. A schedule that already produced runs is kept, because its runs name it: pause it instead.",
  webhook: (h) => `Events of ${String(h.event_source ?? "")} ${STARTED_STAY}`,
  data: (h) => (h.file_deleted ? "The runs it already started stay." : `New versions of ${String(h.file_name ?? "")} ${STARTED_STAY}`),
  policy: (h) => `${onCalls(h)} are no longer decided by this script. Its failures go with it.`,
  transform: (h) => `${onCalls(h)} return what the tool answers, unchanged by this script. Its failures go with it.`,
  watch: (h) => `${onCalls(h)} ${STARTED_STAY}`,
};

// runningVersion is the version a script's tool-call handlers run, 0 when
// none is approved.
function runningVersion(handlers: HandlerDetail[]): number {
  for (const h of handlers) {
    if (isCallHandlerKind(h.kind)) return (h as CallHandlerDetail).running_version ?? 0;
  }
  return 0;
}

// HandlerVersionBanner says when a newer version of a script that decides,
// changes or follows other people's calls waits for an administrator (#2436):
// the approved version keeps running meanwhile. An administrator approves it
// here; its owner is told it waits.
function HandlerVersionBanner({
  scriptId,
  contract,
  handlers,
}: {
  scriptId: string;
  contract: ScriptContract;
  handlers: HandlerDetail[];
}) {
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const first = handlers.find((h) => isCallHandlerKind(h.kind)) as CallHandlerDetail | undefined;
  const approve = useSaveHandler(scriptId, first?.handler);
  if (!first) return null;
  const running = first.running_version ?? 0;
  const waiting = first.waiting_version ?? 0;
  const latest = Math.max(waiting, contract.version);
  if (latest <= running) {
    return isAdmin ? null : (
      <p className="text-xs text-muted-foreground" data-testid="handler-runs-note">
        This script decides, changes or follows other people&apos;s calls. What those calls carried, and what the script
        printed for them, is visible to administrators only.
      </p>
    );
  }
  const runs = running > 0 ? `Version ${running} keeps running.` : "Nothing runs until one is approved.";
  return (
    <Alert data-testid="handler-version-banner">
      <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
        <span>
          {isAdmin
            ? `Version ${latest} waits for approval for handlers. ${runs}`
            : `Version ${latest} waits for an administrator. ${runs}`}
        </span>
        {isAdmin && (
          <Button size="sm" disabled={approve.isPending} onClick={() => approve.mutate({ approve: true })}>
            Approve version {latest}
          </Button>
        )}
      </AlertDescription>
    </Alert>
  );
}

// environmentsOf is the environments a schedule, webhook or data event handler
// of the script may run in (#2696).
function environmentsOf(data: Handlers | undefined): string[] {
  return data?.environments ?? [];
}
