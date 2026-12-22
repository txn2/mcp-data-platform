import { BookOpen, FileCode2 } from "lucide-react";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { ItemProjectsLine } from "@/components/projects/ItemProjectsLine";
import { VendorLibraryNotices } from "./templates/VendorLibraryNotices";
import { useScriptContract } from "@/api/portal/hooks/scripts";
import type { ScriptContract, ScriptParam } from "@/api/portal/hooks/scripts";
import { PageHeader } from "@/components/patterns/PageHeader";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useAuthStore } from "@/stores/auth";
import { ScriptHandlers } from "./ScriptHandlers";
import { ScriptSubmissions } from "./ScriptSubmissions";
import { scheduleLine } from "./cadence";
import { executionState, formatWhen } from "./runFormat";
import { ScriptDelete } from "./ScriptDelete";
import { NameFact } from "./ScriptNameFact";
import { ScriptDocumentation } from "./ScriptDocumentation";
import { ScriptOwnerTransfer } from "./ScriptOwnerTransfer";
import type { ProducedTargetKind } from "@/api/portal/hooks/producers";
import { ScriptSourceEditor } from "./ScriptSourceEditor";
import { ScriptCodeCard } from "./ScriptCodeCard";
import { ScriptFlowView } from "./flow/ScriptFlowView";
import { SourceLines } from "./SourceLines";
import { ScriptTestsView } from "./ScriptTestsView";
import { ScriptVersionHistory } from "./ScriptVersionHistory";
import { ScriptChanges } from "./ScriptChanges";
import { ScriptUsedBy } from "./ScriptUsedBy";
import { ScriptLibraries } from "./ScriptLibraries";
import type { LibraryPin } from "@/api/portal/hooks/libraryPins";
import { ScriptRunHistory } from "./ScriptRunHistory";
import { ScriptRunSections } from "./ScriptRunSections";

// ScriptDetailPage is one script in full: what it is and what it takes, what
// will execute it, on what schedule, and — for its owner — everything it has
// run (#1290), plus what the owner does here. They change the code, and the
// saved version is the version that runs (#1307), after checking it against
// the interpreter and running it once as themselves (#1364); they run it now
// (#1363), which is the same run the schedule produces; and they change the
// schedule, which carries no authority at all.
//
// It is ONE page for both surfaces: an administrator reads and does everything
// an owner does, on every script. Two pages would have meant two answers to
// "what can I do with this script", and the answer differing by which menu
// somebody came in through is the defect this avoids.
//
// The sections are ordered for the person debugging a script (#1406): the
// summary facts, when it fires, what it says about itself, the code, and then
// what the code has actually been doing. Source and run history are adjacent
// because they are read together — an error in the history is answered by the
// text above it.
//
// A library (#1941) is the same page without everything that belongs to
// running: it is never run or scheduled itself, so it has no schedule, no
// Run, no run history, nothing it produced, no state and nobody to grant a
// run to. In their place it says how another script loads it and which
// scripts do.

interface Props {
  scriptId: string;
  onBack: () => void;
  onNavigate: (path: string) => void;
  /** backLabel names where onBack goes, which differs between the two sections. */
  backLabel?: string;
  /** openRunId is one run of this script named by the address, opened in the
   * history without a click (#1405). */
  openRunId?: string;
  /** Where a file this script produced opens for this reader (#1569). The
   * portal and the admin console hold the same file at different addresses;
   * absent, a produced file is named without being linked. */
  filePath?: (kind: ProducedTargetKind, id: string) => string;
  /** basePath is the section another script opens under from this page:
   * /automations or /admin/automations. */
  basePath?: string;
}

export function ScriptDetailPage({
  scriptId,
  onBack,
  onNavigate,
  backLabel = "Automations",
  openRunId,
  filePath,
  basePath = "/automations",
}: Props) {
  const { data, isLoading, error } = useScriptContract(scriptId);

  if (isLoading) {
    return <p className="text-sm text-muted-foreground">Loading script...</p>;
  }
  if (error || !data) {
    return <UnreadableScript backLabel={backLabel} onBack={onBack} />;
  }
  return (
    <ScriptDetail
      scriptId={scriptId}
      data={data}
      onBack={onBack}
      onNavigate={onNavigate}
      backLabel={backLabel}
      openRunId={openRunId}
      filePath={filePath}
      basePath={basePath}
    />
  );
}

// ScriptDetail is the page once the script is in hand, so the states that have
// no script — loading, and one this reader cannot have — are answered above it
// rather than threaded through everything below.
function ScriptDetail({
  scriptId,
  data,
  onBack,
  onNavigate,
  backLabel,
  openRunId,
  filePath,
  basePath,
}: {
  scriptId: string;
  data: {
    contract: ScriptContract;
    owned: boolean;
    source?: string;
    draft_params?: ScriptParam[];
    libraries?: LibraryPin[];
  };
  onBack: () => void;
  onNavigate: (path: string) => void;
  backLabel: string;
  openRunId?: string;
  filePath?: (kind: ProducedTargetKind, id: string) => string;
  basePath: string;
}) {
  const { contract, owned } = data;
  const library = Boolean(contract.library);
  // What belongs to running -- the schedule, and the runs below the code --
  // is the owner's to act on, and a library has none of it (#1941). How its
  // runs have gone is every reader's (#1994): the history, without what a
  // run was given or printed.
  const runs = owned && !library;
  // Moving a script to another person is an administrator's, and the only
  // control on this page that is not the owner's own (#1404).
  const isAdmin = useAuthStore((s) => s.isAdmin());

  const title = contract.display_name || contract.name;
  return (
    <div className="space-y-4">
      <PageHeader
        backLabel={backLabel}
        onBack={onBack}
        icon={library ? BookOpen : FileCode2}
        title={title}
        urn={contract.name}
        actions={<ExecutionBadge contract={contract} />}
      />

      <ItemProjectsLine kind="automation" id={scriptId} name={title} onNavigate={onNavigate} />
      <RefusalNotice contract={contract} />
      <VendorLibraryNotices scriptId={scriptId} />

      <SectionCard title="Details">
        <ScriptFacts scriptId={scriptId} contract={contract} owned={owned} />
      </SectionCard>
      <AttributesCard kind="automation" id={scriptId} onNavigate={onNavigate} />

      {/* What each version does differently, as agreed with the person it
          runs for (#1943), read by owner and reader alike. */}
      <ScriptChanges scriptId={scriptId} />

      {/* What starts it (#2435): its endpoints, schedules and webhook
          sources, read and changed by its owner and an administrator, and a
          form's stored submissions (#2180). */}
      {runs && <ScriptHandlers key={`handlers-${scriptId}`} scriptId={scriptId} contract={contract} />}
      {runs && <ScriptSubmissions key={`submissions-${scriptId}`} scriptId={scriptId} />}

      <ScriptDocumentation scriptId={scriptId} contract={contract} owned={owned} />

      <ScriptCode scriptId={scriptId} data={data} onOpenScript={(id) => onNavigate(`${basePath}/${id}`)} />

      {/* The libraries it loads beside their newest versions (#3252). */}
      <ScriptLibraries scriptId={scriptId} libraries={data.libraries} />

      {/* Which scripts load this library, for every reader: a library is
          loadable by anyone, so who depends on it is not the owner's alone. */}
      {library && <ScriptUsedBy contract={contract} basePath={basePath} onNavigate={onNavigate} />}

      {!library && (
        <ScriptRuns
          scriptId={scriptId}
          contract={contract}
          owned={owned}
          openRunId={openRunId}
          onNavigate={onNavigate}
          filePath={filePath}
        />
      )}

      {isAdmin && <ScriptOwnerTransfer scriptId={scriptId} contract={contract} />}

      {/* Removing the script (#1575), the last thing on the page because it is
          the last thing anybody does to one. It is the owner's control and an
          administrator's — the same reach `owned` already gates the editors by
          — so it is the one destructive act on the page that does not send a
          person to an agent session. Once it lands there is no page here to
          come back to, so the reader goes where the back control goes. */}
      {owned && (
        <ScriptDelete scriptId={scriptId} contract={contract} onDeleted={onBack} />
      )}
    </div>
  );
}

// ScriptRuns is everything on the page about a script's runs: all of it for
// its owner and an administrator, and the history for anyone else, which
// shows how each run went and not what it was given or printed (#1994).
function ScriptRuns({
  scriptId,
  contract,
  owned,
  openRunId,
  onNavigate,
  filePath,
}: {
  scriptId: string;
  contract: ScriptContract;
  owned: boolean;
  openRunId?: string;
  onNavigate: (path: string) => void;
  filePath?: (kind: ProducedTargetKind, id: string) => string;
}) {
  if (!owned) {
    return <ScriptRunHistory scriptId={scriptId} openRunId={openRunId} onNavigate={onNavigate} />;
  }
  return (
    <ScriptRunSections
      scriptId={scriptId}
      contract={contract}
      openRunId={openRunId}
      onNavigate={onNavigate}
      filePath={filePath}
    />
  );
}

// ExecutionBadge is the header's one-word answer to "what is this doing". A
// library's refusal is what it is, not a fault: it is never run (#1941), so
// it is badged as a library rather than as "Not running".
function ExecutionBadge({ contract }: { contract: ScriptContract }) {
  if (contract.library) return <Badge variant="info">Library</Badge>;
  const state = executionState(contract);
  return <Badge variant={state.variant}>{state.label}</Badge>;
}

// RefusalNotice is why nothing will run the script, in the run gate's own
// words. A library says what it is in its header and its Used by section
// instead, so it carries none.
function RefusalNotice({ contract }: { contract: ScriptContract }) {
  const state = executionState(contract);
  if (contract.library || !state.detail) return null;
  return (
    <Alert>
      <AlertDescription>{state.detail}</AlertDescription>
    </Alert>
  );
}

// ScriptCode is the code section: the editor for a reader the script belongs
// to, and the read-only definition for everyone else (#1866).
function ScriptCode({
  scriptId,
  data,
  onOpenScript,
}: {
  scriptId: string;
  data: { contract: ScriptContract; owned: boolean; source?: string; draft_params?: ScriptParam[] };
  onOpenScript: (scriptId: string) => void;
}) {
  const { contract, owned, source } = data;
  if (!owned) {
    return <ScriptSourceReadOnly scriptId={scriptId} contract={contract} source={source} onOpenScript={onOpenScript} />;
  }
  return (
    // Keyed on the script for the same reason the schedule editor is: this
    // component sits at the same position in the tree for every script, so an
    // address change from one script to another would otherwise carry a
    // part-typed edit — and the values a real run binds — onto the next one.
    <ScriptSourceEditor
      key={scriptId}
      scriptId={scriptId}
      contract={contract}
      source={source ?? ""}
      draftParams={draftParamsOf(data)}
      onOpenScript={onOpenScript}
    />
  );
}

// ScriptSourceReadOnly is a script's definition for a reader who does not own
// it (#1866): the code and its history, with nothing to run or change. A
// script is how a resource or an asset was produced, so its code is readable
// by everyone; running, scheduling and editing it stay with its owner.
function ScriptSourceReadOnly({
  scriptId,
  contract,
  source,
  onOpenScript,
}: {
  scriptId: string;
  contract: ScriptContract;
  source?: string;
  onOpenScript: (scriptId: string) => void;
}) {
  return (
    <ScriptCodeCard
      flow={(link) => (
        <ScriptFlowView
          scriptId={scriptId}
          version={contract.version}
          source={source ?? ""}
          sourceSelection={link.selectedLines}
          onShowLines={link.showLines}
        />
      )}
      tests={(link) => (
        <ScriptTestsView
          scriptId={scriptId}
          version={contract.version}
          source={source ?? ""}
          owned={false}
          onShowLines={link.showLines}
        />
      )}
      source={(link) => (
        <div className="space-y-3" data-testid="script-source-readonly">
          <p className="text-xs text-muted-foreground">
            {contract.library
              ? `Read only. Changing this library is ${contract.owner_email || "its owner"}'s and an administrator's.`
              : `Read only. Running, scheduling and changing this script are ${contract.owner_email || "its owner"}'s and an administrator's, and so is what each run was given and printed.`}
          </p>
          <SourceLines
            source={source ?? ""}
            markedLines={link.markedLines}
            onSelectLines={link.onSelectLines}
          />
          <ScriptVersionHistory scriptId={scriptId} contract={contract} owned={false} onOpenScript={onOpenScript} />
        </div>
      )}
    />
  );
}

// UnreadableScript is the page for a script this reader cannot have: deleted,
// or not theirs. The two are deliberately one answer, because distinguishing
// them would tell a reader that a script they may not see exists.
function UnreadableScript({ backLabel, onBack }: { backLabel: string; onBack: () => void }) {
  return (
    <div className="space-y-4">
      <PageHeader backLabel={backLabel} onBack={onBack} icon={FileCode2} title="Automation" />
      <Alert variant="destructive">
        <AlertDescription>
          This script could not be loaded. It may have been deleted, or it may not be yours
          to see.
        </AlertDescription>
      </Alert>
    </div>
  );
}

// draftParamsOf is the contract a dry run binds against: the live record's,
// which the detail route serves to the owner beside the source. It falls back
// to the contract's own parameters for a deployment that predates the field.
function draftParamsOf(data: {
  contract: ScriptContract;
  draft_params?: ScriptParam[];
}): ScriptParam[] {
  return data.draft_params ?? data.contract.params ?? [];
}

// nextFire is the soonest next fire among a script's enabled schedules. The
// times are the server's UTC ISO stamps, which compare as strings.
function nextFire(schedules: NonNullable<ScriptContract["schedules"]>): string | undefined {
  return schedules
    .filter((sc) => sc.enabled && sc.next_run_at)
    .map((sc) => sc.next_run_at as string)
    .reduce<string | undefined>((soonest, at) => (soonest === undefined || at < soonest ? at : soonest), undefined);
}

// ScriptFacts is the summary the whole page rests on: who owns it, which
// version runs, when it next fires, and what a run binds. Ownership is the
// whole of who may see it, so there is no second visibility line to read
// (#1404).
//
// The parameters used to be a section of their own, one card below these five
// lines. They are the same kind of statement — what this script is and what it
// takes — so they are read here rather than found separately (#1406).
function ScriptFacts({ scriptId, contract, owned }: { scriptId: string; contract: ScriptContract; owned: boolean }) {
  const name = <NameFact scriptId={scriptId} contract={contract} owned={owned} />;
  if (contract.library) return <LibraryFacts contract={contract} name={name} />;
  // In words, as every other surface states a cadence (#1405, #1407): the
  // expression is read and written in the schedule editor below, and a reader
  // asking what this script does is not asking what its cron field says.
  const schedules = contract.schedules ?? [];
  const scheduleLines = schedules.map(
    (sc) => `${scheduleLine(sc.cron_spec, sc.timezone)}${sc.enabled ? "" : " — paused"}`,
  );
  const next = nextFire(schedules);
  return (
    <div className="space-y-4">
      <dl className="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-2">
        {name}
        <Fact label="Owner" value={contract.owner_email || "nobody"} />
        <Fact label="Runs" value={`v${contract.version}, the latest saved version`} />
        <ScheduleFact lines={scheduleLines} />
        <Fact label="Next run" value={next ? formatWhen(next) : "—"} />
        <Fact
          label="Status"
          value={contract.enabled ? contract.status : `${contract.status} (disabled)`}
        />
        {contract.state && <Fact label="State" value={stateFact(contract.state, !!contract.runs_withheld)} />}
      </dl>
      <div className="space-y-2">
        <p className="text-xs text-muted-foreground">Parameters</p>
        <ParameterTable contract={contract} />
      </div>
    </div>
  );
}

// LibraryFacts is a library's summary: whose it is, its latest saved version,
// and its status. A library takes no run
// parameters and has no schedule, so neither is stated.
function LibraryFacts({ contract, name }: { contract: ScriptContract; name: ReturnType<typeof NameFact> }) {
  const loads = contract.loads ?? [];
  return (
    <dl className="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-2">
      {name}
      <Fact label="Owner" value={contract.owner_email || "nobody"} />
      <Fact label="Version" value={`v${contract.version}, the latest saved version`} />
      <Fact
        label="Status"
        value={contract.enabled ? contract.status : `${contract.status} (disabled)`}
      />
      {loads.length > 0 && <Fact label="Loads" value={loads.map((l) => `lib:${l}`).join(", ")} />}
    </dl>
  );
}

// stateFact is what the script does with the state it carries between runs
// (#1537), in one line: read from the source, with the revision the platform
// holds. A script that keeps none says so, whatever an old revision says. The
// revision is the owner's and an administrator's to read (#2027): withheld,
// the line says only what the source does.
function stateFact(state: NonNullable<ScriptContract["state"]>, withheld: boolean): string {
  const keeps = state.reads_state || state.saves_state;
  if (!keeps) return "keeps none";
  const does = state.reads_state && state.saves_state
    ? "carried between runs"
    : state.saves_state
      ? "saved, never read"
      : "read, never saved";
  if (withheld) return does;
  return state.revision === 0 ? `${does}, nothing saved yet` : `${does}, revision ${state.revision}`;
}

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="truncate" title={value}>
        {value}
      </dd>
    </div>
  );
}

// ScheduleFact is a script's schedules, one to a line, so none is cut off
// behind another (#2434).
function ScheduleFact({ lines }: { lines: string[] }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{lines.length > 1 ? "Schedules" : "Schedule"}</dt>
      {lines.length === 0 ? (
        <dd>on demand</dd>
      ) : (
        lines.map((line) => (
          <dd key={line} className="truncate" title={line}>
            {line}
          </dd>
        ))
      )}
    </div>
  );
}

// ParameterTable is the contract a run binds against: the live record's
// parameters, which are the latest saved version's.
function ParameterTable({ contract }: { contract: ScriptContract }) {
  const params = contract.params ?? [];
  if (params.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        This script takes no parameters; every run of it computes the same thing.
      </p>
    );
  }
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Name</TableHead>
          <TableHead>Type</TableHead>
          <TableHead>Required</TableHead>
          <TableHead>Description</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {params.map((p) => (
          <TableRow key={p.name}>
            <TableCell className="font-mono text-xs">{p.name}</TableCell>
            <TableCell className="text-xs">{p.type}</TableCell>
            <TableCell className="text-xs">
              {p.required ? "required" : `optional${p.default === undefined ? "" : ` (${String(p.default)})`}`}
            </TableCell>
            <TableCell className="text-xs text-muted-foreground">{p.description || "—"}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
