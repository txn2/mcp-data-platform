import type { CallArguments } from "@/api/admin/types";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { ConfigToggle, update, type ConfigFormProps } from "./fields";

// Whether the records of calls on an api connection keep what callers send
// (#3183): the card on the connection's page, and the setting in its form.

const KEPT = "Records of calls on this connection keep the path, query, headers and body that were sent.";
const NOT_KEPT =
  "Records keep who called, when, the operation, the result and the sizes. The path's values, query, headers and body are not kept.";

/** when is a change's time, to the minute. */
function when(iso: string): string {
  return new Date(iso).toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    year: "numeric",
    hour: "numeric",
    minute: "2-digit",
  });
}

/**
 * pastSentences are what a reader of the records needs to know of the past:
 * since when calls have no arguments, and each earlier stretch of time whose
 * calls have none.
 */
function pastSentences({ kept, changes }: CallArguments): string[] {
  const gaps: string[] = [];
  let off: string | null = null;
  for (const c of changes) {
    if (!c.kept) {
      off ??= c.at;
    } else if (off) {
      gaps.push(`Calls made from ${when(off)} to ${when(c.at)} have none.`);
      off = null;
    }
  }
  if (kept || !off) return gaps;
  return [gaps.length === 0 ? `Calls made before ${when(off)} keep their arguments.` : `Calls made since ${when(off)} have none.`, ...gaps];
}

export function CallArgumentsCard({ state }: { state: CallArguments }) {
  const last = state.changes[state.changes.length - 1];
  // A setting the configuration file decides can differ from the last one
  // saved here, which then says nothing about now.
  const recorded = last?.kept === state.kept ? last : undefined;
  return (
    <SectionCard
      title="Call arguments"
      data-testid="call-arguments"
      action={<Badge variant={state.kept ? "success" : "warning"}>{state.kept ? "Kept" : "Not kept"}</Badge>}
    >
      <p className="text-sm">{[state.kept ? KEPT : NOT_KEPT, ...pastSentences(state)].join(" ")}</p>
      {recorded && (
        <p className="mt-2 text-xs text-muted-foreground">
          Turned {recorded.kept ? "on" : "off"}
          {recorded.by ? ` by ${recorded.by}` : ""}, {when(recorded.at)}
        </p>
      )}
    </SectionCard>
  );
}

/** keepsCallArguments reads the setting as the server does: on unless it is given and is not true. */
function keepsCallArguments(config: Record<string, unknown>): boolean {
  const v = config.keep_call_arguments;
  return v === undefined || v === null || v === true || v === "true";
}

/**
 * KeepCallArgumentsField is the setting in the connection's form. savedKeeps is
 * whether the saved connection keeps them, so switching it off says what saving
 * does before it is saved.
 */
export function KeepCallArgumentsField({ config, onChange, savedKeeps }: ConfigFormProps & { savedKeeps: boolean }) {
  const keeps = keepsCallArguments(config);
  return (
    <div className="space-y-3">
      <ConfigToggle
        label="Keep call arguments"
        help={`${KEPT} Turn it off when callers send personal data here.`}
        checked={keeps}
        onChange={(v) => onChange(update(config, "keep_call_arguments", v))}
      />
      {savedKeeps && !keeps && (
        <Alert variant="warning">
          <AlertTitle className="line-clamp-none">After you save, what callers send here can&apos;t be looked up</AlertTitle>
          <AlertDescription>
            It applies to calls made from then on. Records already stored are not changed. A script that prints, saves or returns a
            value still stores it.
          </AlertDescription>
        </Alert>
      )}
    </div>
  );
}
