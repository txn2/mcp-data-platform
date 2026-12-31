import type { ReactNode } from "react";

import { addHandler, type HandlerSettings, type OfHandler } from "@/api/automations/of";
import { removeSchedule as removeHandler, switchHandler, useHandlerWork } from "@/api/automations/schedules";
import type { HandlerType } from "@/api/automations/types";
import { toastWithUndo } from "@/api/changes";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { whyNot } from "../words";
import { kindName, nameOfHandler, startsRuns } from "./handlerWords";

const LOST: Record<HandlerType, ReactNode> = {
  schedule: "It no longer starts at these times.",
  endpoint: "Its address answers “404 Not found”. The list of its failed requests is deleted too.",
  form: <>People can no longer open the form. Websites that show it show an error. <b>The submissions are kept.</b></>,
  webhook: "New events of the source no longer start the automation. The source and its events are kept.",
  data: "New versions of the file no longer start the automation. The file is kept.",
  project: "What happens in the project no longer starts the automation.",
  policy: <><b>Calls that it would stop or hold for approval go through.</b> The list of its failures is deleted too.</>,
  transform: <><b>People get the answers unchanged, also data that it would hide.</b> The list of its failures is deleted too.</>,
  watch: "Calls on the connection no longer start the automation.",
  integration: "",
};

const SET: (keyof HandlerSettings)[] = [
  "kind", "environment", "args", "cron", "timezone", "ends_on", "event_source", "file", "approvers", "project", "sub_projects", "events", "only_when",
  "endpoint", "methods", "path", "auth_mode", "callers", "bot_check", "checked_methods", "token_audiences", "allowed_origins", "response_mode", "page_cdns", "page_frame_origins", "page_connect_origins", "page_form_origins",
  "rate_limit", "caller_rate_limit", "ip_rate_limit", "timeout_seconds", "max_body_bytes", "max_memory_bytes", "decrypt_personas",
  "connection", "operations", "personas", "users", "everyone", "conditions", "timeout_ms", "on_failure", "items_path", "writes", "order", "plan", "plan_margin", "protected",
];

/** What was set, to make it once more, or to put it back. */
export const settingsToSend = (h: OfHandler): HandlerSettings => ({
  ...Object.fromEntries(SET.map((k) => [k, h[k as keyof OfHandler]] as const).filter(([, v]) => v !== undefined && v !== null && v !== "")),
  ...(h.form && { connection: h.form.connection }),
});

/** Deletes one, with what stops and what stays. It can be made again as it was, under a new id. */
export function DeleteHandler({ handler: h, automation, writes, onClose }: { handler: OfHandler; automation: string; /** Whether the reader can make it again. */ writes: boolean; onClose: () => void }) {
  const work = useHandlerWork<unknown>();
  const kind = kindName(h.type);
  const putBack = async () => {
    const made = await addHandler(automation, settingsToSend(h));
    if (!h.enabled) await switchHandler(made.handler, false);
  };
  const yes = async () => {
    const refused = await work.mutateAsync(() => removeHandler(h.handler)).then(() => null, (err: unknown) => err);
    if (refused) throw new Error(`The ${kind} was not deleted. ${whyNot(refused)}`);
    onClose();
    toastWithUndo(`The ${kind} is deleted`, writes ? () => work.mutateAsync(putBack) : undefined, () => undefined);
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={`Delete this ${kind}?`}
      description={
        <>
          <p className="font-semibold wrap-anywhere">{nameOfHandler(h)}</p>
          <p className="mt-2">{LOST[h.type]}</p>
          <p className="mt-2">{startsRuns(h.type) ? "The runs that it started are kept." : "The records of the calls are kept."}</p>
        </>
      }
      confirmLabel={`Delete the ${kind}`}
      busyLabel="Deleting…"
      destructive
      onConfirm={yes}
    />
  );
}
