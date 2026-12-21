import { useState, type ReactNode } from "react";
import type { StoredFileKind } from "@/api/portal/hooks/fileVersions";
import { useSaveHandler, useSetHandlerEnabled, type DataHandlerDetail, type HandlerDetail, type VersionsNotRun } from "@/api/portal/hooks/scriptHandlers";
import { CodeText, asSentence } from "@/components/patterns/CodeText";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { pathOfRef } from "@/lib/entityRefs";
import { FilePicker, type PickedFile } from "./FilePicker";
import { EnvironmentField } from "./HandlerEnvironment";
import { formatWhen } from "./runFormat";

// A script's data event handlers (#2439): each new version of a resource or an
// asset runs the script once, with the version on run.data, and the people a
// version is put to when the script asks to have it approved.

const KIND_NOUN: Record<StoredFileKind, string> = { resource: "a resource", asset: "an asset" };

/** dataTarget is what a data event handler runs for, in words. */
export function dataTarget(h: HandlerDetail): string {
  return h.file_deleted ? "A deleted file" : `Each new version of ${String(h.file_name ?? "")}`;
}

/** DataHandler is one of them, opened: its file, who approves a version, and the last one it ran for. */
export function DataHandler({ scriptId, handler }: { scriptId: string; handler: DataHandlerDetail }) {
  const setEnabled = useSetHandlerEnabled(handler.handler);
  const [changing, setChanging] = useState(false);
  if (handler.file_deleted) return null;
  if (changing) return <DataHandlerForm scriptId={scriptId} handler={handler} onDone={() => setChanging(false)} />;
  return (
    <div className="space-y-3 text-sm">
      <DataFacts handler={handler} />
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="outline" onClick={() => setChanging(true)}>
          Change
        </Button>
        <Button size="sm" variant="outline" disabled={setEnabled.isPending} onClick={() => setEnabled.mutate(!handler.enabled)}>
          {handler.enabled ? "Turn off" : "Turn on"}
        </Button>
      </div>
      {setEnabled.error && (
        <Alert variant="destructive">
          <AlertDescription>{asSentence(setEnabled.error.message)}</AlertDescription>
        </Alert>
      )}
    </div>
  );
}

function DataFacts({ handler: h }: { handler: DataHandlerDetail }) {
  const environment = String(h.environment ?? "");
  return (
    <dl className="grid grid-cols-1 gap-x-6 gap-y-1 sm:grid-cols-[10rem_minmax(0,1fr)]">
      <Fact term="File">
        <a className="break-words text-primary underline-offset-4 hover:underline" href={`/portal${pathOfRef(h.file) ?? ""}`}>
          {h.file_name}
        </a>
        , {KIND_NOUN[h.file_kind]}
      </Fact>
      {environment && <Fact term="Environment">{environment}</Fact>}
      <Fact term="Approvers">{h.approvers.length > 0 ? h.approvers.join(", ") : "Administrators"}</Fact>
      <Fact term="Last version">{h.last_version ? `v${h.last_version.version}, ran ${formatWhen(h.last_version.at)}` : "None yet"}</Fact>
    </dl>
  );
}

function Fact({ term, children }: { term: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-muted-foreground">{term}</dt>
      <dd className="min-w-0 break-words">{children}</dd>
    </>
  );
}

/** peopleIn are the people and personas a comma-separated field names. */
function peopleIn(text: string): string[] {
  return text.split(/[\s,;]+/).filter(Boolean);
}

/** leftOut says which of the approvers asked for the handler was saved without: the automation's owner cannot approve for it. */
function leftOut(asked: string[], saved: string[]): string | undefined {
  const kept = new Set(saved.map((a) => a.toLowerCase()));
  const gone = asked.find((a) => !kept.has(a.toLowerCase()));
  return gone && `${gone} owns the automation, so is not one of its approvers.`;
}

interface FormProps {
  scriptId: string;
  /** The handler being changed; left out to add one. */
  handler?: DataHandlerDetail;
  /** onDone is told what the save answered, or nothing for a cancel. */
  onDone: (saved?: { warning?: string }) => void;
}

/**
 * DataHandlerForm adds a data event handler, or changes the approvers and the
 * environment of the one given: a handler's file does not change.
 */
export function DataHandlerForm({ scriptId, handler, onDone }: FormProps) {
  const words = handler ? CHANGING : ADDING;
  const [file, setFile] = useState<PickedFile | null>(null);
  const start = handler ?? NEW;
  const [approvers, setApprovers] = useState(start.approvers.join(", "));
  const [environment, setEnvironment] = useState(String(start.environment ?? ""));
  const save = useSaveHandler(scriptId, handler?.handler);
  const id = `data-${start.handler}`;
  const submit = () => {
    const named = peopleIn(approvers);
    save.mutate(
      { kind: "data", approvers: named, environment, ...(file ? { file: file.reference } : {}) },
      { onSuccess: (saved) => onDone({ warning: leftOut(named, (saved as DataHandlerDetail).approvers) }) },
    );
  };
  return (
    <div className="space-y-3 text-sm">
      {!handler && <FileChoice id={id} onPick={setFile} />}
      <ApproversField id={`${id}-approvers`} value={approvers} onChange={setApprovers} />
      <EnvironmentField id={`${id}-environment`} value={environment} onChange={setEnvironment} />
      {save.error && <NotSaved title={words.refused} why={refusal(save.error.message, file)} />}
      <div className="flex gap-2">
        <Button size="sm" disabled={save.isPending || !(handler ?? file)} onClick={submit}>
          {words.save}
        </Button>
        <Button size="sm" variant="ghost" disabled={save.isPending} onClick={() => onDone()}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

const ADDING = { save: "Add data event", refused: "The handler was not added" };
const CHANGING = { save: "Save", refused: "The handler was not changed" };

/** NEW is what an empty form starts from. */
const NEW: Pick<DataHandlerDetail, "handler" | "approvers" | "environment"> = { handler: "new", approvers: [], environment: "" };

function ApproversField({ id, value, onChange }: { id: string; value: string; onChange: (value: string) => void }) {
  return (
    <div className="max-w-sm space-y-1">
      <Label htmlFor={id}>Approvers</Label>
      <Input id={id} value={value} onChange={(e) => onChange(e.target.value)} />
      <p className="text-xs text-muted-foreground">People or personas asked when the automation needs a version approved. Empty: administrators.</p>
    </div>
  );
}

function NotSaved({ title, why }: { title: string; why: string }) {
  return (
    <Alert variant="destructive">
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription>
        <p>
          <CodeText text={asSentence(why)} />
        </p>
      </AlertDescription>
    </Alert>
  );
}

// FileChoice is what a new handler runs for: a resource or an asset, found by
// its name.
function FileChoice({ id, onPick }: { id: string; onPick: (file: PickedFile | null) => void }) {
  const [kind, setKind] = useState<StoredFileKind>("resource");
  return (
    <>
      <p className="text-muted-foreground">Runs once for each new version of a file, with the version on run.data.</p>
      <div className="space-y-1">
        <Label htmlFor={`${id}-kind`}>Kind</Label>
        <select
          id={`${id}-kind`}
          className="h-9 w-full max-w-sm rounded-md border bg-background px-2 text-sm"
          value={kind}
          onChange={(e) => {
            setKind(e.target.value as StoredFileKind);
            onPick(null);
          }}
        >
          <option value="resource">Resource</option>
          <option value="asset">Asset</option>
        </select>
      </div>
      <div className="max-w-sm space-y-1">
        <Label htmlFor={`${id}-file`}>File</Label>
        <FilePicker key={kind} id={`${id}-file`} kind={kind} onPick={onPick} />
        <p className="text-xs text-muted-foreground">A file you own. An administrator can choose any.</p>
      </div>
    </>
  );
}

// refusal is why a save was refused, with the file called what the reader chose
// it by: the server repeats its reference, and ends on the kind of refusal.
function refusal(message: string, file: PickedFile | null): string {
  const why = message.replace(/: not allowed$/, "");
  return file ? why.split(file.reference).join(file.name) : why;
}

const versions = (n: number) => (n === 1 ? "1 version" : `${n} versions`);

// VersionsNotRunAlert is the versions of its file a data event handler started
// no run for: how many since its last run, the last one, and why. The next run
// the handler starts takes it away.
export function VersionsNotRunAlert({ notRun }: { notRun: VersionsNotRun | undefined }) {
  if (!notRun) return null;
  return (
    <Alert variant="warning" data-testid="versions-not-run">
      <AlertTitle>{versions(notRun.count)} started no run</AlertTitle>
      <AlertDescription>
        <p>
          The last was v{notRun.version}, {formatWhen(notRun.at)}. <CodeText text={asSentence(notRun.reason)} />
        </p>
      </AlertDescription>
    </Alert>
  );
}

/** VersionsNotRunBadge counts them in a list of handlers. */
export function VersionsNotRunBadge({ notRun }: { notRun: VersionsNotRun | undefined }) {
  if (!notRun) return null;
  return (
    <Badge variant="warning" data-testid="versions-not-run-badge">
      {versions(notRun.count)} not run
    </Badge>
  );
}
