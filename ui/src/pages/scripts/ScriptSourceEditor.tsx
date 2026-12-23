import { useState } from "react";
import {
  useDryRunScript,
  useRunScript,
  useSaveScriptSource,
  useScriptConnections,
  useValidateScriptSource,
} from "@/api/portal/hooks/scripts";
import { ApiError } from "@/api/portal/client";
import type {
  ScriptBehaviorDifference,
  ScriptConnectionChoice,
  ScriptContract,
  ScriptDryRun,
  ScriptParam,
  ScriptValidation,
} from "@/api/portal/hooks/scripts";
import type { SharedFunction } from "@/api/portal/hooks/sharedCode";
import { SourceEditor } from "@/components/SourceEditor";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { SharedCodeNotice } from "./SharedCodeNotice";
import { Label } from "@/components/ui/label";
import { CT } from "@/lib/contentType";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { ScriptFlowView } from "./flow/ScriptFlowView";
import { ScriptChangeDialog } from "./ScriptChangeDialog";
import { ScriptCodeCard } from "./ScriptCodeCard";
import { DryRunReport, ValidationReport } from "./ScriptDraftChecks";
import {
  boundParams,
  declaresConnection,
  missingRequired,
  ScriptParameterForm,
  type Values,
} from "./ScriptParameterForm";
import { LibrarySaveNotice, RunButtons } from "./ScriptEditorRunControls";
import { PreviewButton } from "./endpoints/FormPublish";
import { definesForm } from "@/api/portal/hooks/approvals";
import { ScriptTestsView } from "./ScriptTestsView";
import { ScriptVersionHistory } from "./ScriptVersionHistory";

// ScriptSourceEditor is the code, editable by the person who owns it (#1307),
// checkable by them before saving the version that runs (#1364), and runnable
// from the same place (#1406).
//
// Until this existed, changing a script meant asking an agent to do it — an odd
// thing to require of the owner of a script who is looking straight at the
// code. It is the same editor the portal uses for every other source document
// (components/SourceEditor over lib/codemirror), told the content is Python:
// Starlark is a Python dialect, so the highlighting is the language's own.
//
// Run and Dry run sit side by side because they are the same question asked of
// two texts: Run executes the saved version, a dry run executes what is on
// screen. Running used to be its own section at the top of the page, which put
// the button somewhere other than the code it executes; somebody debugging a
// script reads the code, runs it, and reads the output, and all three are here.
//
// Neither check introduces authority: validate executes nothing at all, and a
// dry run is the author's own session, reaching exactly what they reach and
// persisting nothing unless its author asks it to. What they change is that a
// saved version has been parsed,
// what it reaches is known to its author, and somebody has run it.

interface Props {
  scriptId: string;
  contract: ScriptContract;
  /** The live script's code, served to its owner with the contract. */
  source: string;
  /** The parameter contract a run and a dry run bind against, read beside the
   * source. */
  draftParams: ScriptParam[];
  /** Opens another script a change saved with this one. */
  onOpenScript?: (scriptId: string) => void;
}

export function ScriptSourceEditor({
  scriptId,
  contract,
  source,
  draftParams,
  onOpenScript,
}: Props) {
  const save = useSaveScriptSource(scriptId);
  const validate = useValidateScriptSource(scriptId);
  const dryRun = useDryRunScript(scriptId);
  const run = useRunScript(scriptId);
  // draft is the unsaved edit. Null means "no edit in progress", which is what
  // keeps a background refetch of the contract from discarding typing.
  const [draft, setDraft] = useState<string | null>(null);
  // submitted is the text the last save sent, so the editor can tell a real
  // change from a re-save of identical text before the contract refetches.
  const [submitted, setSubmitted] = useState<string | null>(null);
  // results holds what the last action said, as one value. Each action replaces
  // the whole of it, because a validate report next to a dry run of different
  // source — or a save outcome from two edits ago — is worse than no report:
  // the author cannot tell which text any of it describes.
  const [results, setResults] = useState<Results>(NOTHING_YET);
  const [values, setValues] = useState<Values>({});
  // allowWrites lifts the dry run's write barrier for the next run. It resets
  // to off after each one: writing for real is a decision about one run, and a
  // sticky checkbox would make the next dry run write because the last one had
  // to (#1664).
  const [allowWrites, setAllowWrites] = useState(false);
  // change is a save refused because the edit changes what the automation
  // does (#1942): the text that was sent and what it does differently, held
  // while the person saving writes the change down.
  const [change, setChange] = useState<{
    source: string;
    differences: ScriptBehaviorDifference[];
  } | null>(null);

  const params = draftParams;
  // A dry run executes as the author, so the connections it may name are the
  // ones the author's persona reaches (#1361).
  const { data: connections } = useScriptConnections(
    scriptId,
    declaresConnection(params),
  );

  // A library (#1941) is never run, as itself or as a draft: it has no main()
  // for either to execute, so the controls and the form that feed a run are
  // absent rather than refused by the platform.
  const library = Boolean(contract.library);
  const current = draft ?? source;
  const changed = current !== (submitted ?? source);
  useUnsavedChangesGuard(changed);
  const busy =
    save.isPending || validate.isPending || dryRun.isPending || run.isPending;
  const unbound = missingRequired(params, values);
  const fail = (fallback: string) => (e: unknown) =>
    setResults({
      ...NOTHING_YET,
      failure: e instanceof Error ? e.message : fallback,
    });

  const submit = (summary?: string) => {
    setResults(NOTHING_YET);
    const sent = summary === undefined ? current : (change?.source ?? current);
    save.mutate(
      summary === undefined
        ? { source: sent }
        : { source: sent, change_summary: summary, user_agreed: true },
      {
        onSuccess: (res) => {
          setChange(null);
          setResults({ ...NOTHING_YET, outcome: res.message, shared: res.shared_code ?? [] });
          setSubmitted(sent);
          // The applied edit IS the live source now, so the draft is dropped
          // and the editor follows the record.
          if (res.applied) setDraft(null);
        },
        onError: (e) => {
          const differences = behaviorChange(e);
          if (differences) {
            setChange({ source: sent, differences });
            return;
          }
          setChange(null);
          fail("The source could not be saved")(e);
        },
      },
    );
  };

  const check = () => {
    setResults(NOTHING_YET);
    validate.mutate(current, {
      onSuccess: (report) => setResults({ ...NOTHING_YET, report }),
      onError: fail("The source could not be checked"),
    });
  };

  const execute = () => {
    setResults(NOTHING_YET);
    dryRun.mutate(
      {
        source: current,
        params: boundParams(params, values),
        allow_writes: allowWrites,
      },
      {
        onSuccess: (ran) => setResults({ ...NOTHING_YET, ran }),
        onError: fail("The dry run could not be started"),
      },
    );
    setAllowWrites(false);
  };

  const queue = () => {
    setResults(NOTHING_YET);
    run.mutate(boundParams(params, values), {
      onSuccess: (res) => setResults({ ...NOTHING_YET, queued: res.message }),
      onError: fail("The run could not be queued"),
    });
  };

  const revert = () => {
    setDraft(null);
    setSubmitted(null);
    setResults(NOTHING_YET);
  };

  return (
    <ScriptCodeCard
      action={
        <EditorActions
          busy={busy}
          reverting={current === source}
          changed={changed}
          unbound={unbound}
          validating={validate.isPending}
          running={dryRun.isPending}
          queueing={run.isPending}
          // A script the run gate would refuse gets no Run control at all: the
          // refusal is the gate's own, stated once at the top of the page, and
          // a button that cannot work is worse than its absence.
          runnable={!contract.refusal}
          library={library}
          preview={!library && definesForm(current) ? { scriptId, source: current } : undefined}
          onRevert={revert}
          onValidate={check}
          onDryRun={execute}
          onRun={queue}
          onSave={() => submit()}
        />
      }
      // The diagram is of the saved version, the one that runs: an unsaved
      // edit is drawn once it is saved.
      flow={(link) => (
        <ScriptFlowView
          scriptId={scriptId}
          version={contract.version}
          owned
          source={source}
          sourceSelection={link.selectedLines}
          onShowLines={link.showLines}
        />
      )}
      tests={(link) => (
        <ScriptTestsView
          scriptId={scriptId}
          version={contract.version}
          source={source}
          owned
          onShowLines={link.showLines}
        />
      )}
      source={(link) => (
        <div className="space-y-3">
          {library ? (
            <LibrarySaveNotice version={contract.version} />
          ) : (
            <SaveNotice
              runnable={!contract.refusal}
              version={contract.version}
              changed={changed}
            />
          )}

          <SourceEditor
            content={current}
            contentType={CT.python}
            fileName={`${contract.name}.star`}
            onChange={(value) => setDraft(value)}
            markedLines={link.markedLines}
            onSelectLines={link.onSelectLines}
          />

          {!library && (
            <>
              <RunParams
                params={params}
                values={values}
                disabled={busy}
                connections={connections?.data}
                onChange={(name, value) => setValues({ ...values, [name]: value })}
              />

              <AllowWrites
                checked={allowWrites}
                disabled={busy}
                onChange={setAllowWrites}
              />
            </>
          )}

          <EditorResults
            results={results}
            changed={changed}
            contract={contract}
          />

          <ScriptVersionHistory scriptId={scriptId} contract={contract} onOpenScript={onOpenScript} />

          {change && (
            <ScriptChangeDialog
              differences={change.differences}
              saving={save.isPending}
              onSave={(summary) => submit(summary)}
              onCancel={() => setChange(null)}
            />
          )}
        </div>
      )}
    />
  );
}

// behaviorChange is the differences a save was refused for when it changed
// what the automation does (409, #1942), or null for any other failure.
function behaviorChange(e: unknown): ScriptBehaviorDifference[] | null {
  if (!(e instanceof ApiError) || e.status !== 409) return null;
  const body = e.body as
    { differences?: ScriptBehaviorDifference[] } | undefined;
  return body?.differences && body.differences.length > 0
    ? body.differences
    : null;
}

// Results is what the last action said. All five are cleared together, so the
// panel below the editor always describes one action on one text.
interface Results {
  outcome: string | null;
  /** shared is what the last save said already exists elsewhere (#2273). */
  shared: SharedFunction[];
  failure: string | null;
  queued: string | null;
  report: ScriptValidation | null;
  ran: ScriptDryRun | null;
}

const NOTHING_YET: Results = {
  outcome: null,
  shared: [],
  failure: null,
  queued: null,
  report: null,
  ran: null,
};

// EditorActions is what an author does with an edit, in the order they do it:
// undo it, check it, rehearse it, run the version in force, and send it.
function EditorActions({
  busy,
  reverting,
  changed,
  unbound,
  validating,
  running,
  queueing,
  runnable,
  library,
  preview,
  onRevert,
  onValidate,
  onDryRun,
  onRun,
  onSave,
}: {
  busy: boolean;
  reverting: boolean;
  changed: boolean;
  /** The required parameters still unbound, which is what makes a run
   * unavailable and what the line under the buttons names. */
  unbound: string[];
  validating: boolean;
  running: boolean;
  queueing: boolean;
  runnable: boolean;
  /** A library offers neither run: it has no main() to execute (#1941). */
  library: boolean;
  /** A form's source on screen, which Preview form renders unsaved (#2494). */
  preview?: { scriptId: string; source: string };
  onRevert: () => void;
  onValidate: () => void;
  onDryRun: () => void;
  onRun: () => void;
  onSave: () => void;
}) {
  return (
    // Wrapping, because five buttons do not fit a narrow card header. Without
    // it the header's min-content is the sum of all five and the page scrolls
    // sideways to reach Save — the same defect this section's run history
    // below was fixed for.
    <div className="flex flex-col items-end gap-1">
      <div className="flex flex-wrap items-center justify-end gap-2">
        <Button
          size="sm"
          variant="ghost"
          disabled={reverting || busy}
          onClick={onRevert}
        >
          Revert
        </Button>
        <Button
          size="sm"
          variant="outline"
          disabled={busy}
          onClick={onValidate}
        >
          {validating ? "Checking..." : "Validate"}
        </Button>
        {preview && <PreviewButton scriptId={preview.scriptId} source={preview.source} label="Preview form" disabled={busy} />}
        {!library && (
          <RunButtons
            disabled={busy || unbound.length > 0}
            running={running}
            queueing={queueing}
            runnable={runnable}
            onDryRun={onDryRun}
            onRun={onRun}
          />
        )}
        <Button size="sm" disabled={!changed || busy} onClick={onSave}>
          Save
        </Button>
      </div>
      <UnboundNotice unbound={unbound} />
    </div>
  );
}

// UnboundNotice is why a control is unavailable, rendered beside the control: a
// disabled button with its reason a screen-height away, below the editor, is a
// dead end.
function UnboundNotice({ unbound }: { unbound: string[] }) {
  if (unbound.length === 0) return null;
  return (
    <p className="text-xs text-muted-foreground">
      {unbound.join(", ")} {unbound.length === 1 ? "is" : "are"} required before
      a run.
    </p>
  );
}

// RunParams is what an execution binds, for both of the ones this section
// offers. It is absent for a script that declares no parameters, which is most
// of them.
function RunParams({
  params,
  values,
  disabled,
  connections,
  onChange,
}: {
  params: ScriptParam[];
  values: Values;
  disabled: boolean;
  connections?: ScriptConnectionChoice[];
  onChange: (name: string, value: string) => void;
}) {
  if (params.length === 0) return null;
  return (
    <div className="space-y-2">
      <p className="text-xs text-muted-foreground">
        Run and Dry run both bind these values. A dry run writes nothing unless
        you ask it to, so they affect what it computes and not what it leaves
        behind.
      </p>
      <ScriptParameterForm
        form="run"
        params={params}
        values={values}
        disabled={disabled}
        connections={connections}
        onChange={onChange}
      />
    </div>
  );
}

// AllowWrites lifts the dry run's write barrier for the next run.
//
// A dry run refuses a platform.call that persists, which is what makes it a
// rehearsal of a landing pipeline rather than a run of it. The exception is a
// pipeline whose next step reads what the last one created, and that is a
// decision about one run made by the person who owns what it writes — so it is
// a control beside the button, not a setting.
function AllowWrites({
  checked,
  disabled,
  onChange,
}: {
  checked: boolean;
  disabled: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <Label className="items-start gap-2 rounded-md border bg-muted/40 p-2 text-xs font-normal">
      <input
        type="checkbox"
        checked={checked}
        disabled={disabled}
        onChange={(e) => onChange(e.target.checked)}
        className="mt-0.5"
      />
      <span className="min-w-0">
        <span className="font-medium">Write for real</span>
        <span className="mt-0.5 block text-muted-foreground">
          A dry run stops at a platform.call that persists — creating a
          resource, registering a table, executing a statement — and only
          measures each platform.export, so a landing pipeline can be rehearsed
          without landing. Tick this for one run when a later step needs what an
          earlier one creates; the run then writes as you, exports included, and
          reports every write it made.
        </span>
      </span>
    </Label>
  );
}

// EditorResults is what the last action said. The save outcome is withheld
// while the text has changed since: a message about code the author has already
// edited past describes something that is no longer on screen.
function EditorResults({
  results,
  changed,
  contract,
}: {
  results: Results;
  changed: boolean;
  contract: ScriptContract;
}) {
  return (
    <>
      {results.failure && (
        <Alert variant="destructive">
          <AlertDescription>{results.failure}</AlertDescription>
        </Alert>
      )}
      {results.outcome && !changed && (
        <Alert>
          <AlertDescription>{results.outcome}</AlertDescription>
        </Alert>
      )}
      {results.outcome && !changed && <SharedCodeNotice shared={results.shared} />}
      {results.queued && (
        <Alert>
          <AlertDescription>{results.queued}</AlertDescription>
        </Alert>
      )}
      {results.report && (
        <ValidationReport report={results.report} contract={contract} />
      )}
      {results.ran && <DryRunReport result={results.ran} />}
    </>
  );
}

// SaveNotice says what each control will do before it is pressed.
//
// It names the version Run executes, and says so again when the editor holds
// an unsaved edit: the two controls sit side by side over one parameter form,
// and the difference between them is which text they execute. Somebody who
// edits, presses Run, and reads output from the old code has been told nothing
// by a page that only said "the saved version".
function SaveNotice({
  runnable,
  version,
  changed,
}: {
  runnable: boolean;
  version: number;
  changed: boolean;
}) {
  return (
    <p className="text-xs text-muted-foreground">
      Saving makes this the version that runs: run_script executes it and any
      schedule fires it, presenting the roles you hold when you save. Validate
      and dry run check the edit first — a dry run executes what is on screen,
      as you, and persists nothing.{" "}
      {runnable
        ? `Run executes version ${version} — the latest saved one — under the script's own identity, which is the run a schedule produces.`
        : "Nothing will execute this script, for the reason stated above, so there is no Run here until it is back in service."}
      {runnable && changed && (
        <span className="text-foreground">
          {" "}
          The edit below is not saved, so Run still executes version {version};
          Dry run is what executes what you see.
        </span>
      )}
    </p>
  );
}
