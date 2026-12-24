import { useId, useMemo, useState, type ReactNode } from "react";
import { AlertTriangle, Folder, Library, Loader2, X } from "lucide-react";
import { useFacets } from "@/api/resources/hooks";
import type { FolderMovePlan } from "@/api/resources/types";
import { ModalShell } from "@/components/ModalShell";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { formatBytes } from "@/lib/format";
import { comparePaths } from "@/lib/sortByName";
import { useDebounced } from "@/lib/useDebounced";
import { cn } from "@/lib/utils";
import { displayPath, type ResourceRoot } from "../scopes";
import { folderName } from "../parts/pathRules";
import { isUnder, joinPath, parentPath, segments } from "../parts/tree";
import { folderMoveBody, siteWords, useFolderMovePlan, type FolderPlace } from "./folderMove";
import { plural } from "./model";
import { useProgressive } from "./progressive";

const NAME_PAUSE_MS = 300;

/** A choice as it stands: the library, the folder in it, and the name the moved folder takes. */
interface Choice {
  root: ResourceRoot;
  parent: string;
  name: string;
}

function lastSegment(path: string): string {
  return path.slice(path.lastIndexOf("/") + 1);
}

/** Whether a choice is somewhere the folder is not already. */
function goesElsewhere(from: FolderPlace, to: FolderPlace, name: string): boolean {
  return name !== "" && !(to.root.key === from.root.key && to.path === from.path);
}

/** Where the folder goes as it is chosen, and what the server says that does. */
function useChoice(from: FolderPlace, to: string, busy: boolean) {
  const [choice, setChoice] = useState<Choice>({ root: from.root, parent: parentPath(to), name: lastSegment(to) });
  const typed = folderName(choice.name);
  const name = useDebounced(typed, NAME_PAUSE_MS);
  const target: FolderPlace = { root: choice.root, path: joinPath(choice.parent, name) };
  const chosen = goesElsewhere(from, target, name);
  const plan = useFolderMovePlan(folderMoveBody(from, target), chosen && !busy);
  const settled = chosen && name === typed && !plan.isFetching;
  return {
    choice,
    setChoice,
    target,
    chosen,
    checking: chosen && !settled && !busy,
    answer: settled ? plan.data : undefined,
    refused: settled && plan.error ? errorText(plan.error) : "",
  };
}

/** The move itself: running, and what refused it. */
function useRunning() {
  const [busy, setBusy] = useState(false);
  const [refusal, setRefusal] = useState("");
  const run = async (move: () => Promise<void>) => {
    setBusy(true);
    setRefusal("");
    try {
      await move();
    } catch (err) {
      setRefusal(errorText(err));
      setBusy(false);
    }
  };
  return { busy, refusal, clear: () => setRefusal(""), run };
}

/** Whether a plan can be carried out as it stands, with what was accepted. */
function runnable(plan: FolderMovePlan | undefined, accepted: string): boolean {
  return !!plan && plan.conflict_count === 0 && (plan.confirm ?? "") === accepted;
}

/**
 * MoveFolderDialog is Move to on one folder (#3570): the library, the folder
 * in it and the name it takes there, then what the move would do before it is
 * run: how much it carries, who can open the files now and after, the names in
 * its way, and the sites that would stop serving them.
 */
export function MoveFolderDialog({
  from,
  to = from.path,
  libraries,
  canFile,
  onClose,
  onMove,
}: {
  from: FolderPlace;
  /** Where a rename or a drop was taking the folder when it was refused. */
  to?: string;
  /** The libraries the caller writes, the folder's own among them. */
  libraries: ResourceRoot[];
  /** Whether the caller writes at a path of a library. */
  canFile: (root: ResourceRoot, path: string) => boolean;
  onClose: () => void;
  /** Runs the move; it throws what refused it. */
  onMove: (to: FolderPlace, confirm: string) => Promise<void>;
}) {
  const [accepted, setAccepted] = useState("");
  const { busy, refusal, clear, run } = useRunning();
  const { choice, setChoice, target, chosen, checking, answer, refused } = useChoice(from, to, busy);
  const pick = (next: Partial<Choice>) => {
    clear();
    setAccepted("");
    setChoice((c) => ({ ...c, ...next }));
  };
  return (
    <Shell
      title={`Move ${lastSegment(from.path)}`}
      busy={busy}
      ready={runnable(answer, accepted)}
      onClose={onClose}
      onRun={() => void run(() => onMove(target, accepted))}
    >
      <Refused why={refusal || refused} />
      <LibraryPick value={choice.root} libraries={libraries} disabled={busy} onChange={(root) => pick({ root, parent: "" })} />
      <FolderPick from={from} choice={choice} canFile={canFile} disabled={busy} onPick={(parent) => pick({ parent })} />
      <NamePick value={choice.name} disabled={busy} onChange={(name) => pick({ name })} />
      <p className="text-xs break-words text-muted-foreground" data-testid="move-destination">
        {chosen ? `Destination: ${displayPath(target.root, target.path)}` : "Choose another library, folder or name."}
      </p>
      {checking && (
        <p className="flex items-center gap-2 text-sm text-muted-foreground" role="status">
          <Loader2 className="size-4 animate-spin" /> Checking what moves...
        </p>
      )}
      {answer && <Plan plan={answer} accepted={accepted !== ""} onAccept={(yes) => setAccepted(yes ? (answer.confirm ?? "") : "")} />}
      {busy && (
        <p className="text-sm text-muted-foreground" role="status" data-testid="move-progress">
          Moving the folder. All of it moves, or none of it does.
        </p>
      )}
    </Shell>
  );
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : "The folder could not be moved.";
}

/** The frame: the title, the choices, Cancel and Move folder. */
function Shell({
  title,
  busy,
  ready,
  onClose,
  onRun,
  children,
}: {
  title: string;
  busy: boolean;
  ready: boolean;
  onClose: () => void;
  onRun: () => void;
  children: ReactNode;
}) {
  return (
    <ModalShell
      onClose={onClose}
      label={title}
      busy={busy}
      bodyClass="space-y-3 p-4"
      header={
        <div className="flex items-center justify-between gap-2 border-b p-4">
          <h2 className="min-w-0 truncate text-lg font-semibold">{title}</h2>
          <Button variant="ghost" size="icon-sm" onClick={onClose} disabled={busy} aria-label="Close">
            <X />
          </Button>
        </div>
      }
      footer={
        <div className="flex justify-end gap-2 border-t p-4">
          <Button variant="outline" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button onClick={onRun} disabled={busy || !ready}>
            {busy && <Loader2 className="animate-spin" />}
            Move folder
          </Button>
        </div>
      }
    >
      {children}
    </ModalShell>
  );
}

/** The libraries the caller writes, the projects under their own heading. */
function LibraryPick({
  value,
  libraries,
  disabled,
  onChange,
}: {
  value: ResourceRoot;
  libraries: ResourceRoot[];
  disabled: boolean;
  onChange: (root: ResourceRoot) => void;
}) {
  const id = useId();
  const projects = libraries.filter((l) => l.project);
  const option = (l: ResourceRoot) => (
    <option key={l.key} value={l.key}>
      {l.target.scope === "persona" ? `${l.label} persona` : l.label}
    </option>
  );
  return (
    <div className="space-y-1">
      <Label htmlFor={id}>Library</Label>
      <select
        id={id}
        className="h-9 w-full rounded-md border bg-background px-3 text-sm"
        value={value.key}
        disabled={disabled}
        onChange={(e) => {
          const next = libraries.find((l) => l.key === e.target.value);
          if (next) onChange(next);
        }}
      >
        {libraries.filter((l) => !l.project).map(option)}
        {projects.length > 0 && <optgroup label="Projects">{projects.map(option)}</optgroup>}
      </select>
    </div>
  );
}

/** The library's folders the moved one can go in, its top level first. */
function FolderPick({
  from,
  choice,
  canFile,
  disabled,
  onPick,
}: {
  from: FolderPlace;
  choice: Choice;
  canFile: (root: ResourceRoot, path: string) => boolean;
  disabled: boolean;
  onPick: (path: string) => void;
}) {
  const { root, parent } = choice;
  const tree = useFacets(root.params);
  const own = root.key === from.root.key;
  // A folder cannot go inside itself, so its own subtree is not offered.
  const choices = useMemo(() => {
    const paths = (tree.data?.folders ?? []).map((f) => f.path).filter((p) => !(own && isUnder(p, from.path)));
    return ["", ...paths.sort(comparePaths)].filter((p) => canFile(root, p));
  }, [tree.data, own, from.path, root, canFile]);
  const drawn = useProgressive(choices.length, choices.indexOf(parent), root.key);
  return (
    <div className="space-y-1">
      <p className="text-sm font-medium">Folder</p>
      <div className="max-h-48 overflow-auto rounded-md border p-1" role="listbox" aria-label="Destination folder" data-testid="move-picker">
        {tree.isLoading && <p className="px-2 py-1 text-xs text-muted-foreground">Loading folders...</p>}
        {tree.error && <p className="px-2 py-1 text-xs text-destructive">The folders could not be read.</p>}
        {choices.slice(0, drawn.limit).map((p) => (
          <button
            key={p}
            type="button"
            role="option"
            aria-selected={p === parent}
            disabled={disabled}
            className={cn(
              "flex h-[26px] w-full items-center gap-1.5 rounded-[5px] pr-2 text-left text-sm hover:bg-accent",
              p === parent && "bg-primary/10",
            )}
            style={{ paddingLeft: 8 + segments(p).length * 14 }}
            onClick={() => onPick(p)}
          >
            {p === "" ? <Library className="size-4 shrink-0 text-muted-foreground" /> : <Folder className="size-4 shrink-0 text-[hsl(217_30%_55%)]" />}
            <span className="truncate">{p === "" ? `Top level of ${root.label}` : lastSegment(p)}</span>
          </button>
        ))}
        {drawn.more && <div ref={drawn.sentinel} aria-hidden className="h-px" />}
      </div>
    </div>
  );
}

/** The name the folder takes where it goes. */
function NamePick({ value, disabled, onChange }: { value: string; disabled: boolean; onChange: (name: string) => void }) {
  const id = useId();
  const saved = folderName(value);
  return (
    <div className="space-y-1">
      <Label htmlFor={id}>Folder name</Label>
      <Input id={id} value={value} disabled={disabled} aria-invalid={saved === "" || undefined} onChange={(e) => onChange(e.target.value)} />
      {saved === "" && (
        <p role="alert" className="text-xs text-destructive">
          Use at least one letter or digit, such as spring-photos.
        </p>
      )}
      {saved !== "" && saved !== value && (
        <p className="text-xs text-muted-foreground">
          Saved as <span className="font-mono break-all text-foreground">{saved}</span>
        </p>
      )}
    </div>
  );
}

function Refused({ why }: { why: string }) {
  if (!why) return null;
  return (
    <Alert variant="destructive">
      <AlertDescription>{why}</AlertDescription>
    </Alert>
  );
}

function sentence(words: string): string {
  return words.charAt(0).toUpperCase() + words.slice(1);
}

/** What the move would do. */
function Plan({ plan, accepted, onAccept }: { plan: FolderMovePlan; accepted: boolean; onAccept: (yes: boolean) => void }) {
  const same = plan.readers_now === plan.readers_after;
  return (
    <div className="space-y-3" data-testid="move-plan">
      <p className="text-sm">
        {plural(plan.files, "file")} ({formatBytes(plan.size_bytes)}) in {plural(plan.folders, "folder")}.
      </p>
      <dl className="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[auto_minmax(0,1fr)]" data-testid="move-readers">
        <dt className="text-muted-foreground">{same ? "Can open the files" : "Can open the files now"}</dt>
        <dd>{sentence(plan.readers_now)}</dd>
        {!same && (
          <>
            <dt className="text-muted-foreground">After the move</dt>
            <dd className="font-medium">{sentence(plan.readers_after)}</dd>
          </>
        )}
      </dl>
      {plan.conflict_count > 0 && <Conflicts plan={plan} />}
      {plan.confirm && <SitesAffected plan={plan} accepted={accepted} onAccept={onAccept} />}
    </div>
  );
}

function Conflicts({ plan }: { plan: FolderMovePlan }) {
  const more = plan.conflict_count - plan.conflicts.length;
  return (
    <Alert variant="destructive" data-testid="move-conflicts">
      <AlertDescription>
        <p>These names are already taken there, so nothing can move. Choose another folder or name.</p>
        <ul className="max-h-32 list-disc overflow-y-auto pl-4">
          {plan.conflicts.map((c) => (
            <li key={c.uri} className="break-words">
              {c.name || "A file you cannot open"} <span className="font-mono text-xs break-all">{c.uri}</span>
            </li>
          ))}
        </ul>
        {more > 0 && <p>And {more} more.</p>}
      </AlertDescription>
    </Alert>
  );
}

function SitesAffected({ plan, accepted, onAccept }: { plan: FolderMovePlan; accepted: boolean; onAccept: (yes: boolean) => void }) {
  return (
    <Alert variant="warning" data-testid="move-sites">
      <AlertTriangle />
      <AlertDescription>
        <p>Files in this folder are served by {siteWords(plan.sites)}. They stop being served when the folder moves.</p>
        <label className="mt-1 flex items-start gap-2 font-medium">
          <input type="checkbox" className="mt-0.5" checked={accepted} onChange={(e) => onAccept(e.target.checked)} />
          Move it anyway
        </label>
      </AlertDescription>
    </Alert>
  );
}
