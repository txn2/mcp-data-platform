import { useId, useState } from "react";
import { Eye } from "lucide-react";
import { useMarkRunLookedAt } from "@/api/portal/hooks/scripts";
import type { ScriptRun, ScriptRunDetail } from "@/api/portal/hooks/scripts";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { formatWhen } from "./runFormat";

// A failed run somebody looked at (#3170): the tag its rows carry, and, in the
// open run, who looked, when and what they found, or the control that records
// it for a person who may change the script.

/** LOOKED_NOTE_MAX is the longest note the server records. */
const LOOKED_NOTE_MAX = 2000;

/** LookedAtBadge is the tag beside a failed run's status, nothing until somebody looked. */
export function LookedAtBadge({ run }: { run: Pick<ScriptRun, "looked_at"> }) {
  if (!run.looked_at) return null;
  return <Badge variant="muted">looked at</Badge>;
}

export function RunLooked({
  scriptId,
  run,
  mayChange,
}: {
  scriptId: string;
  run: ScriptRunDetail;
  /** mayChange is whether the reader may change the script, who are the ones who record this. */
  mayChange: boolean;
}) {
  if (run.looked_at) {
    return (
      <div className="rounded-md border bg-background p-3 text-xs" data-testid="run-looked-at">
        <span className="font-medium">{run.looked_by ? `Looked at by ${run.looked_by}` : "Looked at"}</span>{" "}
        <span className="text-muted-foreground">{formatWhen(run.looked_at)}</span>
        {run.looked_note && (
          <p className="pt-1 break-words whitespace-pre-wrap">{run.looked_note}</p>
        )}
      </div>
    );
  }
  if (!mayChange || run.status !== "failed") return null;
  return <MarkLookedAt scriptId={scriptId} runId={run.id} />;
}

// MarkLookedAt is the button, and the note it asks for once pressed.
function MarkLookedAt({ scriptId, runId }: { scriptId: string; runId: string }) {
  const id = useId();
  const [writing, setWriting] = useState(false);
  const [note, setNote] = useState("");
  const mark = useMarkRunLookedAt(scriptId);
  if (!writing) {
    return (
      <Button size="sm" variant="outline" onClick={() => setWriting(true)}>
        <Eye aria-hidden />
        Mark as looked at
      </Button>
    );
  }
  const written = note.trim();
  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault();
        mark.mutate({ runID: runId, note: written });
      }}
    >
      <Label htmlFor={id}>What did you find?</Label>
      <Textarea
        id={id}
        aria-describedby={`${id}-hint`}
        autoFocus
        maxLength={LOOKED_NOTE_MAX}
        rows={3}
        value={note}
        onChange={(e) => setNote(e.target.value)}
      />
      <p id={`${id}-hint`} className="text-xs text-muted-foreground">
        Everyone who can open this run reads it. Don't paste passwords or keys.
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" size="sm" disabled={written === "" || mark.isPending}>
          {mark.isPending ? "Saving..." : "Save"}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={mark.isPending}
          onClick={() => {
            mark.reset();
            setWriting(false);
          }}
        >
          Cancel
        </Button>
        {mark.isError && (
          <span role="alert" className="text-xs text-red-700 dark:text-red-300">
            {mark.error.message}
          </span>
        )}
      </div>
    </form>
  );
}
