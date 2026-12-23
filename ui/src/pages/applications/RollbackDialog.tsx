import { useState } from "react";
import type { ApplicationDetail, ApplicationEnvironment } from "@/api/portal/hooks/applications";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { formatWhen } from "./applicationFormat";
import { envSchemaOf } from "./environmentModel";

// RollbackDialog asks before an environment goes back one release (#3550). It
// names the release the environment goes to, and that release is what is sent:
// one released while the question is open does not change the answer given.
export function RollbackDialog({
  detail,
  env,
  onClose,
  onConfirm,
}: {
  detail: ApplicationDetail;
  env: ApplicationEnvironment;
  onClose: () => void;
  onConfirm: (release: number) => void;
}) {
  // As it stood when the question was asked, whatever the page reads next.
  const [{ from, to }] = useState({ from: env.release, to: env.release - 1 });
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      destructive
      title={`Roll back ${env.name} to release ${to}?`}
      description={`${detail.application.name} ${env.name} runs release ${from} now. It goes back to release ${to}${madeBy(detail, to)}.${migrationsText(detail, env.name)}`}
      confirmLabel={`Roll back to release ${to}`}
      onConfirm={() => onConfirm(to)}
    />
  );
}

/** madeBy says who made a release, when, and the note they left. */
function madeBy(detail: ApplicationDetail, number: number): string {
  const release = detail.releases.find((r) => r.number === number);
  if (!release) return "";
  const note = release.note ? `: “${release.note}”` : "";
  return `, made by ${release.created_by} on ${formatWhen(release.created_at)}${note}`;
}

/** migrationsText says what happens to the schema: one the environment shares
 * with another is left as it is, and with no schema there is nothing to say. */
function migrationsText(detail: ApplicationDetail, env: string): string {
  const schema = envSchemaOf(detail, env);
  if (!schema) return "";
  if (schema.shared) return ` Its schema is shared with ${schema.shared}, so no database migration is reverted.`;
  return " Database migrations applied since then are reverted if each can be, which can remove data added since.";
}
