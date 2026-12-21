import { Fragment } from "react";
import type { ScriptVersion } from "@/api/admin/types";
import { Button } from "@/components/ui/button";

// The automations one change saved together (#3200), under a version's
// summary: each with the version it was saved as, the others opening their own
// page. One the reader cannot open is counted, not named.
export function SavedTogether({
  version,
  onOpenScript,
}: {
  version: ScriptVersion;
  onOpenScript?: (scriptId: string) => void;
}) {
  const together = version.saved_together;
  if (!together) return null;
  const { scripts, others } = together;
  return (
    <p className="text-xs text-muted-foreground" data-testid="saved-together">
      One change across {scripts.length + others} automations:{" "}
      <span className="text-foreground">
        {scripts.map((s, i) => (
          <Fragment key={s.id}>
            {i > 0 && ", "}
            {s.id === version.script_id || !onOpenScript ? (
              s.name
            ) : (
              <Button
                type="button"
                variant="link"
                className="inline h-auto p-0 text-xs break-all whitespace-normal"
                onClick={(e) => {
                  e.stopPropagation();
                  onOpenScript(s.id);
                }}
                onKeyDown={(e) => e.stopPropagation()}
              >
                {s.name}
              </Button>
            )}{" "}
            v{s.version}
          </Fragment>
        ))}
        {others > 0 && `, and ${others} ${others === 1 ? "other" : "others"}`}
      </span>
    </p>
  );
}
