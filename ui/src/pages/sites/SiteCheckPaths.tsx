import { useState } from "react";
import {
  MAX_CHECKED_PATHS,
  pathLines,
  readResourceText,
  useCheckPaths,
  type PathCheck,
} from "@/api/portal/hooks/sitePaths";
import type { Site, SiteEnvironment } from "@/api/portal/hooks/sites";
import { useResources } from "@/api/resources/hooks";
import type { Resource } from "@/api/resources/types";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { saveBlob } from "@/lib/download";
import { LISTED, answerWords, checkCSV, countLines } from "./checkPathsFormat";
import { errorText } from "./siteFormat";

// Check addresses (#3150): what each of a list of paths gets from an
// environment, from a pasted list or a text resource.

const COUNT_VARIANT: Record<string, "success" | "info" | "danger" | "muted"> = {
  page: "success",
  redirect: "info",
  not_found: "danger",
};

type Checked = { paths: string[]; check: PathCheck };

export function CheckPathsDialog({
  site,
  env,
  onClose,
}: {
  site: Site;
  env: SiteEnvironment;
  onClose: () => void;
}) {
  const run = useCheckPaths(site.name, env.name);
  const [text, setText] = useState("");
  const [resource, setResource] = useState<Resource | null>(null);
  const [refusal, setRefusal] = useState("");
  const [checking, setChecking] = useState(0);
  const [done, setDone] = useState<Checked | null>(null);

  const check = async () => {
    setRefusal("");
    let paths: string[];
    try {
      paths = pathLines(resource ? await readResourceText(resource.id) : text);
    } catch (e) {
      setRefusal(errorText(e, "The resource could not be read."));
      return;
    }
    if (paths.length > MAX_CHECKED_PATHS) {
      setRefusal(
        `It has ${paths.length.toLocaleString()} paths; one check takes up to ${MAX_CHECKED_PATHS.toLocaleString()}.`,
      );
      return;
    }
    setChecking(paths.length);
    run.mutate(paths, {
      onSuccess: (got) => setDone({ paths, check: got }),
      onError: (e) => setRefusal(errorText(e, "The check failed.")),
      onSettled: () => setChecking(0),
    });
  };
  const again = () => {
    setDone(null);
    setRefusal("");
  };

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Check addresses on {env.name}</DialogTitle>
          <DialogDescription>
            {site.name}
            {env.release > 0 && ` · release ${env.release}`}
          </DialogDescription>
        </DialogHeader>
        {done ? (
          <CheckResult site={site.name} done={done} />
        ) : (
          <CheckForm
            text={text}
            onText={setText}
            resource={resource}
            onResource={setResource}
            checking={checking}
            refusal={refusal}
          />
        )}
        <DialogFooter>
          {done ? (
            <>
              <Button
                variant="outline"
                onClick={() =>
                  saveBlob(
                    new Blob([checkCSV(done.paths, done.check)], {
                      type: "text/csv",
                    }),
                    `${site.name}-${env.name}-paths.csv`,
                  )
                }
              >
                Download CSV
              </Button>
              <Button onClick={again}>Check another list</Button>
            </>
          ) : (
            <>
              <Button variant="outline" onClick={onClose}>
                Cancel
              </Button>
              <Button
                disabled={
                  checking > 0 || (!resource && pathLines(text).length === 0)
                }
                onClick={() => void check()}
              >
                {checking > 0 ? "Checking…" : "Check"}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

type FormProps = {
  text: string;
  onText: (t: string) => void;
  resource: Resource | null;
  onResource: (r: Resource | null) => void;
  checking: number;
  refusal: string;
};

function CheckForm({
  text,
  onText,
  resource,
  onResource,
  checking,
  refusal,
}: FormProps) {
  if (checking > 0)
    return (
      <p className="text-sm text-muted-foreground">
        Checking… {checking.toLocaleString()} paths
      </p>
    );
  return (
    <div className="space-y-3">
      <div className="space-y-1">
        <Label htmlFor="check-paths">Paths, one per line</Label>
        <Textarea
          id="check-paths"
          rows={7}
          className="font-mono text-xs"
          value={text}
          disabled={resource !== null}
          onChange={(e) => onText(e.target.value)}
        />
      </div>
      <p className="text-xs text-muted-foreground">
        Up to {MAX_CHECKED_PATHS.toLocaleString()}. Or check the paths listed in
        a resource:
      </p>
      <TextResourcePicker chosen={resource} onChoose={onResource} />
      {refusal && (
        <Alert variant="destructive">
          <AlertTitle>The list was not checked</AlertTitle>
          <AlertDescription>{refusal}</AlertDescription>
        </Alert>
      )}
    </div>
  );
}

function isText(r: Resource): boolean {
  return (
    r.mime_type.startsWith("text/") || /\.(txt|csv|list)$/i.test(r.filename)
  );
}

function TextResourcePicker({
  chosen,
  onChoose,
}: {
  chosen: Resource | null;
  onChoose: (r: Resource | null) => void;
}) {
  const [q, setQ] = useState("");
  const [open, setOpen] = useState(false);
  const { data, isLoading } = useResources({
    q: q.trim() || undefined,
    limit: 25,
  });
  if (chosen) {
    return (
      <div className="flex items-center gap-2 text-sm">
        <span className="truncate font-mono text-xs">
          /{chosen.path}/{chosen.filename}
        </span>
        <Button size="sm" variant="ghost" onClick={() => onChoose(null)}>
          Clear
        </Button>
      </div>
    );
  }
  if (!open) {
    return (
      <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
        Choose a resource
      </Button>
    );
  }
  const texts = (data?.resources ?? []).filter(isText);
  return (
    <div className="space-y-2">
      <Label htmlFor="check-paths-search">Search Resources</Label>
      <Input
        id="check-paths-search"
        value={q}
        onChange={(e) => setQ(e.target.value)}
      />
      {isLoading && <p className="text-sm text-muted-foreground">Loading…</p>}
      {!isLoading && texts.length === 0 && (
        <p className="text-sm text-muted-foreground">No text file matches.</p>
      )}
      <div className="max-h-40 space-y-1 overflow-auto">
        {texts.map((r) => (
          <button
            key={r.id}
            type="button"
            className="block w-full truncate rounded border px-3 py-2 text-left font-mono text-xs hover:bg-accent"
            onClick={() => onChoose(r)}
          >
            /{r.path}/{r.filename}
          </button>
        ))}
      </div>
    </div>
  );
}

function CheckResult({ site, done }: { site: string; done: Checked }) {
  const { check } = done;
  const listed = check.not_pages.slice(0, LISTED);
  const more = check.not_pages.length - listed.length;
  return (
    <div className="space-y-3">
      <p className="text-sm font-medium">
        {check.checked.toLocaleString()} paths checked on {check.environment}
      </p>
      <div className="flex flex-wrap gap-1.5">
        {countLines(check).map((c) => (
          <Badge key={c.result} variant={COUNT_VARIANT[c.result] ?? "muted"}>
            {c.text}
          </Badge>
        ))}
      </div>
      {check.note && (
        <Alert>
          <AlertDescription>{check.note}</AlertDescription>
        </Alert>
      )}
      {listed.length > 0 && (
        <div className="space-y-1">
          <p className="text-xs text-muted-foreground">
            Every path that is not served as a page:
          </p>
          <div className="max-h-72 overflow-auto rounded border">
            <Table aria-label={`Paths of ${site} that are not pages`}>
              <TableHeader>
                <TableRow>
                  <TableHead>Path</TableHead>
                  <TableHead>What it gets</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {listed.map((a, i) => {
                  const w = answerWords(a);
                  return (
                    <TableRow key={`${a.path}-${i}`} className="align-top">
                      <TableCell className="whitespace-normal break-all font-mono text-xs">
                        {a.path}
                      </TableCell>
                      <TableCell className="whitespace-normal">
                        <span className="block">{w.head}</span>
                        {w.detail && (
                          <span className="block text-xs text-muted-foreground">
                            {w.detail}
                          </span>
                        )}
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </div>
          {more > 0 && (
            <p className="text-xs text-muted-foreground">
              …{more.toLocaleString()} more. Download CSV has every path.
            </p>
          )}
        </div>
      )}
    </div>
  );
}
