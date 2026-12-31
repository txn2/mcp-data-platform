import { useId, useState } from "react";
import { Trash2 } from "lucide-react";

import { alikeNames, type AlikeName } from "@/api/admin/hooks/attributeGroups";
import { useDeleteLog, useSaveLog, type LogsSettings } from "@/api/admin/hooks/logs";
import type { Log } from "@/api/portal/hooks/logs";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Form } from "@/components/ui/form";
import { Note } from "@/components/ui/say";
import { SettingsSection } from "@/components/ui/settings-section";
import { sameValue, saySaveFailed } from "@/lib/detail";
import { askToLeave, useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { Alike, Losses } from "../attributeGroups/Questions";
import { FieldRows } from "./FieldRows";
import { FormPreview } from "./FormPreview";
import { draftOf, inputOf, lossesOf, type LogDraft } from "./logDraft";
import { LogRules, LogTop } from "./LogParts";

interface Props {
  settings: LogsSettings;
  /** The one that is changed. Left out for a new one. */
  log?: Log;
  onClose: () => void;
}

/** Saves the log, after the questions a save can ask. */
function useSaving({ settings, log, onClose }: Props, draft: LogDraft, release: () => void) {
  const put = useSaveLog();
  const [asked, setAsked] = useState<{ losses?: string[]; alike?: AlikeName[] }>({});
  const [failure, setFailure] = useState("");
  const save = async (accepted = false) => {
    setFailure("");
    try {
      const saved = await put.mutateAsync({ key: log?.key, log: inputOf(draft, settings.connectable), accepted });
      release();
      toast({ text: `${saved.label} saved` });
      onClose();
    } catch (error) {
      const alike = alikeNames(error);
      setAsked({ alike });
      if (!alike) setFailure(saySaveFailed(error));
    }
  };
  const submit = () => {
    const losses = lossesOf(draft, log);
    if (losses.length > 0) setAsked({ losses });
    else void save();
  };
  return { asked, failure, busy: put.isPending, save, submit, back: () => setAsked({}) };
}

/** One log: what an entry of it holds, where it is recorded and by whom, with the entry form beside it (#3712). */
export function LogEditor(props: Props) {
  const { settings, log, onClose } = props;
  const [start] = useState(() => draftOf(log));
  const [draft, setDraft] = useState(start);
  const [dropping, setDropping] = useState(false);
  const form = useId();
  const release = useUnsavedChangesGuard(!sameValue(draft, start));
  const { asked, failure, busy, save, submit, back } = useSaving(props, draft, release);
  const set = (part: Partial<LogDraft>) => setDraft((now) => ({ ...now, ...part }));
  const parts = { draft, set };
  return (
    <>
      <nav aria-label="Breadcrumb" className="mb-1"><Button type="button" variant="link" size="text" onClick={() => askToLeave(onClose)}>Settings › Logbooks</Button></nav>
      <SettingsSection
        title={log?.label ?? "New logbook"}
        actions={<>
          {log && <Button type="button" variant="ghost" onClick={() => setDropping(true)}><Trash2 aria-hidden />Delete…</Button>}
          <Button type="button" variant="outline" disabled={busy} onClick={() => askToLeave(onClose)}>Cancel</Button>
          <Button type="submit" form={form} busy={busy && "Saving…"}>Save</Button>
        </>}
        side={<FormPreview draft={draft} />}
      >
        {failure && <Note tone="error" title="The logbook could not be saved">{failure}</Note>}
        <Card className="p-3 md:p-4">
          <Form id={form} className="gap-5" onSubmit={submit}>
            <LogTop {...parts} />
            <FieldRows draft={draft} onFields={(fields) => set({ fields })} />
            <LogRules {...parts} connectable={settings.connectable} />
          </Form>
        </Card>
      </SettingsSection>
      {asked.losses && <Losses title="Save these changes?" act="Save" says={asked.losses} busy={busy} onSave={() => void save()} onBack={back} />}
      {asked.alike && <Alike names={asked.alike} what="Logbook" typed={draft.label.trim()} renamed={log !== undefined} busy={busy} onNew={() => void save(true)} onBack={back} />}
      {log && <DeleteLog log={log} open={dropping} onOpen={setDropping} onDeleted={() => { release(); onClose(); }} />}
    </>
  );
}

function DeleteLog({ log, open, onOpen, onDeleted }: { log: Log; open: boolean; onOpen: (open: boolean) => void; onDeleted: () => void }) {
  const drop = useDeleteLog();
  const same = { open, onOpenChange: onOpen };
  const held = log.entries ?? 0;
  if (held > 0) {
    return <ConfirmDialog {...same} blocked title={`${log.label} has ${plural(held, "entry", "entries")}`} description="Only a logbook without entries can be deleted. To stop new entries, set Projects to “Selected by a Lead”, and turn the logbook off in the details of each project." />;
  }
  const go = async () => {
    await drop.mutateAsync(log.key);
    toast({ text: `${log.label} deleted` });
    onDeleted();
  };
  return <ConfirmDialog {...same} destructive title={`Delete ${log.label}?`} description="It has no entries. This cannot be undone." confirmLabel="Delete logbook" cancelLabel="Cancel" onConfirm={go} />;
}
