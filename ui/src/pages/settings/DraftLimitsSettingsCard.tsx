import { useCallback, useMemo } from "react";
import { Plus, Timer } from "lucide-react";
import {
  useDraftLimits,
  usePersonas,
  useSetDraftLimits,
  type DraftLimitsResponse,
} from "@/api/admin/hooks";
import { Button } from "@/components/ui/button";
import { ConfigField, ConfigSelect } from "./connections/fields";
import { SettingsCard } from "./panels";
import {
  ErrorBanner,
  SaveButton,
  SaveFeedbackBanners,
  UpdatedByMeta,
} from "./settingsChrome";
import { useSettingsDraft } from "./useSettingsDraft";

interface Row {
  persona: string;
  seconds: string;
}

interface Draft {
  rows: Row[];
}

/** rowError is what is wrong with one row's limit as typed, or null. */
export function rowError(
  row: Row,
  maxSeconds: number,
  defaultSeconds: number,
): string | null {
  const n = Number(row.seconds);
  if (row.seconds.trim() === "" || !Number.isInteger(n))
    return "A whole number of seconds.";
  if (n > maxSeconds)
    return `${n} seconds is more than the ceiling of ${maxSeconds} set by scripts.draft.max_seconds.`;
  if (n <= defaultSeconds)
    return `More than ${defaultSeconds}, the limit every draft has.`;
  return null;
}

/** draftOf is the saved limits as the card edits them. */
function draftOf(data: DraftLimitsResponse | undefined): Draft | undefined {
  return data ? { rows: data.personas.map((p) => ({ persona: p.persona, seconds: String(p.seconds) })) } : undefined;
}

/** limitsValid is a draft every row of which names a persona once and holds a limit the server takes. */
function limitsValid(draft: Draft | undefined, data: DraftLimitsResponse | undefined): draft is Draft {
  if (!draft || !data) return false;
  const named = draft.rows.every((r) => r.persona !== "" && rowError(r, data.max_seconds, data.default_seconds) === null);
  return named && new Set(draft.rows.map((r) => r.persona)).size === draft.rows.length;
}

// DraftLimitsSettingsCard is how long people other than administrators may
// run a draft (#3246): a persona listed here may run drafts up to its limit,
// past 60 seconds in the background.
export function DraftLimitsSettingsCard({
  isReadOnly,
}: {
  isReadOnly: boolean;
}) {
  const { data, isLoading, error, refetch } = useDraftLimits();
  const save = useSetDraftLimits();
  const server = useMemo(() => draftOf(data), [data]);
  const s = useSettingsDraft<Draft>(server);
  const { draft } = s;
  const valid = limitsValid(draft, data);

  const handleSave = useCallback(() => {
    if (!draft || !valid) return;
    s.clearError();
    save.mutate(
      {
        personas: draft.rows.map((r) => ({
          persona: r.persona,
          seconds: Number(r.seconds),
        })),
      },
      { onSuccess: s.saved, onError: s.failed },
    );
  }, [draft, valid, save, s]);

  return (
    <SettingsCard
      icon={Timer}
      title="Draft limits"
      description="How long people other than administrators may run a draft."
      feedback={
        <SaveFeedbackBanners
          saveError={s.saveError ? `Not saved. ${s.saveError}` : null}
          dirty={s.dirty}
        />
      }
      action={
        <div className="flex items-center gap-3">
          <UpdatedByMeta
            updatedBy={data?.updated_by}
            updatedAt={data?.updated_at}
          />
          {!isReadOnly && (
            <SaveButton
              dirty={s.dirty && valid}
              saving={save.isPending}
              saveSuccess={s.saveSuccess}
              onSave={handleSave}
            />
          )}
        </div>
      }
    >
      <DraftLimitsContent
        data={data}
        draft={draft}
        isLoading={isLoading}
        error={error}
        onRetry={() => void refetch()}
        isReadOnly={isReadOnly}
        onEdit={s.edit}
      />
    </SettingsCard>
  );
}

// DraftLimitsContent is the card's rows, or why they are not shown yet.
function DraftLimitsContent({
  data,
  draft,
  isLoading,
  error,
  onRetry,
  isReadOnly,
  onEdit,
}: {
  data: DraftLimitsResponse | undefined;
  draft: Draft | undefined;
  isLoading: boolean;
  error: Error | null;
  onRetry: () => void;
  isReadOnly: boolean;
  onEdit: (next: Draft) => void;
}) {
  return (
    <>
      {error && <ErrorBanner message={error.message} onRetry={onRetry} />}
      {isLoading || !draft || !data ? (
        !error && <p className="text-sm text-muted-foreground">Loading...</p>
      ) : (
        <DraftLimitsBody data={data} draft={draft} isReadOnly={isReadOnly} onEdit={onEdit} />
      )}
    </>
  );
}

function DraftLimitsBody({
  data,
  draft,
  isReadOnly,
  onEdit,
}: {
  data: DraftLimitsResponse;
  draft: Draft;
  isReadOnly: boolean;
  onEdit: (next: Draft) => void;
}) {
  const { data: personas } = usePersonas();
  const names = (personas?.personas ?? []).map((p) => p.name);
  const add = () =>
    onEdit({
      rows: [
        ...draft.rows,
        { persona: "", seconds: String(Math.min(300, data.max_seconds)) },
      ],
    });
  const set = (i: number, row: Row) =>
    onEdit({ rows: draft.rows.map((r, j) => (j === i ? row : r)) });
  const remove = (i: number) =>
    onEdit({ rows: draft.rows.filter((_, j) => j !== i) });
  return (
    <div className="space-y-4">
      <p className="text-sm">
        Administrators may run drafts up to{" "}
        <strong>{data.max_seconds} seconds</strong>, set by{" "}
        <code className="font-mono text-xs">scripts.draft.max_seconds</code>.
        Everyone else is held to {data.default_seconds} seconds unless a persona
        they hold is listed here.
      </p>
      {draft.rows.length === 0 ? (
        <div className="flex flex-col items-center gap-3 rounded-md border border-dashed p-8 text-center">
          <Timer className="size-4 text-muted-foreground" />
          <p className="text-sm text-muted-foreground">
            Only administrators can run drafts longer than{" "}
            {data.default_seconds} seconds. Add a persona to allow longer
            drafts.
          </p>
          {!isReadOnly && (
            <Button type="button" variant="outline" size="sm" onClick={add}>
              <Plus />
              Add persona
            </Button>
          )}
        </div>
      ) : (
        <fieldset disabled={isReadOnly} className="space-y-3">
          {draft.rows.map((row, i) => {
            const taken = new Set(
              draft.rows.filter((_, j) => j !== i).map((r) => r.persona),
            );
            const options = names
              .filter((n) => !taken.has(n))
              .map((n) => ({ value: n, label: n }));
            return (
              <div
                key={i}
                className="grid grid-cols-1 items-start gap-3 sm:grid-cols-[1fr_10rem_auto]"
              >
                <ConfigSelect
                  label="Persona"
                  value={row.persona}
                  onChange={(v) => set(i, { ...row, persona: v })}
                  options={options}
                />
                <ConfigField
                  label="Limit (seconds)"
                  type="number"
                  mono
                  value={row.seconds}
                  onChange={(v) => set(i, { ...row, seconds: v })}
                  error={rowError(row, data.max_seconds, data.default_seconds)}
                />
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="sm:mt-6"
                  onClick={() => remove(i)}
                >
                  Remove
                </Button>
              </div>
            );
          })}
          {!isReadOnly && (
            <Button type="button" variant="outline" size="sm" onClick={add}>
              <Plus />
              Add persona
            </Button>
          )}
        </fieldset>
      )}
      <p className="text-xs text-muted-foreground">
        A draft past {data.default_seconds} seconds runs in the background:{" "}
        <code className="font-mono">run_draft</code> answers a run id at once
        and <code className="font-mono">get_run</code> reads it. One person has
        at most 2 background drafts running. Only an administrator changes these
        limits.
      </p>
    </div>
  );
}
