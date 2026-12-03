import { useEffect, useState } from "react";
import { AlertCircle, RefreshCw } from "lucide-react";

import {
  type CatalogKnowledge as Knowledge,
  type KnowledgeAutomationView,
  type KnowledgePageView,
  useCatalogKnowledge,
  useKnowledgeAction,
  useSaveCatalogKnowledge,
  useVendorPageVisibility,
} from "@/api/admin/hooks";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { KnowledgeUpdate } from "./KnowledgeUpdate";
import {
  CHECK_INTERVALS,
  automationName,
  changeBy,
  changeSummary,
  olderLoaders,
  trustState,
  when,
} from "./knowledgeText";

// The Knowledge section of an API catalog (#2880): where the vendor's archive
// of pages and automations is, whether an update applies or waits, which of
// the catalog's connections are trusted, and what each import made of every
// page and automation.

export function CatalogKnowledge({ catalogID, isReadOnly }: { catalogID: string; isReadOnly: boolean }) {
  const { data: k, isLoading, error } = useCatalogKnowledge(catalogID);
  if (isLoading) return null;
  if (error || !k) {
    return (
      <SectionCard title="Knowledge">
        <Alert variant="destructive">
          <AlertCircle />
          <AlertDescription>The catalog's knowledge could not be read.</AlertDescription>
        </Alert>
      </SectionCard>
    );
  }
  return (
    <SectionCard title="Knowledge">
      <div className="space-y-5">
        <KnowledgeSettings k={k} isReadOnly={isReadOnly} />
        <TrustNotice k={k} />
        <Connections k={k} />
        {k.configured && <CheckLine k={k} isReadOnly={isReadOnly} />}
        {k.pending && <KnowledgeUpdate catalogID={catalogID} change={k.pending} isReadOnly={isReadOnly} />}
        {k.pages.length > 0 && <Pages k={k} isReadOnly={isReadOnly} />}
        {k.automations.length > 0 && <Automations k={k} />}
        {k.history.length > 0 && <History k={k} />}
      </div>
    </SectionCard>
  );
}

/** useKnowledgeDraft holds the settings form: a URL typed in (empty keeps
 * the stored one), whether updates wait, and how often to check. */
function useKnowledgeDraft(k: Knowledge) {
  const save = useSaveCatalogKnowledge();
  const [url, setURL] = useState("");
  const [hold, setHold] = useState(k.hold);
  const [interval, setInterval] = useState(k.refresh_interval_seconds || 86400);
  const [message, setMessage] = useState<string | null>(null);
  useEffect(() => {
    setHold(k.hold);
    setInterval(k.configured ? k.refresh_interval_seconds : 86400);
  }, [k.hold, k.refresh_interval_seconds, k.configured]);
  const typed = url.trim();
  const settingsChanged = k.configured && (hold !== k.hold || interval !== k.refresh_interval_seconds);
  const onSave = async () => {
    setMessage(null);
    try {
      await save.mutateAsync({
        catalogID: k.catalog,
        input: { ...(typed ? { url: typed } : {}), hold, refresh_interval_seconds: interval },
      });
      setURL("");
    } catch (e) {
      setMessage(e instanceof Error ? e.message : "The settings were not saved.");
    }
  };
  return {
    url, setURL, hold, setHold, interval, setInterval, message, onSave,
    dirty: typed !== "" || settingsChanged,
    saving: save.isPending,
  };
}

function KnowledgeSettings({ k, isReadOnly }: { k: Knowledge; isReadOnly: boolean }) {
  const d = useKnowledgeDraft(k);
  return (
    <div className="space-y-3">
      {!k.configured && (
        <p className="text-sm text-muted-foreground">
          This catalog has no knowledge URL. A vendor that publishes pages and automations for agents gives you the
          address of its archive.
        </p>
      )}
      <URLField k={k} isReadOnly={isReadOnly} value={d.url} onChange={d.setURL} />
      <div className="grid gap-3 md:grid-cols-2 md:max-w-2xl">
        <UpdatesField hold={d.hold} onChange={d.setHold} disabled={isReadOnly} />
        <IntervalField interval={d.interval} onChange={d.setInterval} disabled={isReadOnly} />
      </div>
      {d.message && (
        <Alert variant="destructive" role="alert">
          <AlertDescription>{d.message}</AlertDescription>
        </Alert>
      )}
      {!isReadOnly && (
        <Button type="button" size="sm" onClick={d.onSave} disabled={!d.dirty || d.saving}>
          Save
        </Button>
      )}
    </div>
  );
}

function URLField({
  k,
  isReadOnly,
  value,
  onChange,
}: {
  k: Knowledge;
  isReadOnly: boolean;
  value: string;
  onChange: (v: string) => void;
}) {
  return (
    <div className="space-y-1.5">
      <Label htmlFor="knowledge-url" className="text-xs">
        Knowledge URL
      </Label>
      {isReadOnly ? (
        <code className="block break-all text-sm">{k.url || "Not set"}</code>
      ) : (
        <Input
          id="knowledge-url"
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={k.url || "https://"}
          className="font-mono text-sm"
        />
      )}
      <p className="text-xs text-muted-foreground">
        The vendor's archive of pages and automations. Administrators who manage catalogs can read it; it is left out
        of errors, reports and notifications.
        {k.configured && !isReadOnly && " Leave it empty to keep the address saved."}
      </p>
    </div>
  );
}

function UpdatesField({ hold, onChange, disabled }: { hold: boolean; onChange: (v: boolean) => void; disabled: boolean }) {
  return (
    <div className="space-y-1.5">
      <Label className="text-xs">Updates</Label>
      <Select value={hold ? "hold" : "apply"} onValueChange={(v) => onChange(v === "hold")} disabled={disabled}>
        <SelectTrigger aria-label="Updates">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="apply">Apply as they arrive</SelectItem>
          <SelectItem value="hold">Hold each for an administrator to accept</SelectItem>
        </SelectContent>
      </Select>
    </div>
  );
}

function IntervalField({
  interval,
  onChange,
  disabled,
}: {
  interval: number;
  onChange: (v: number) => void;
  disabled: boolean;
}) {
  const offered = CHECK_INTERVALS.some((i) => i.value === interval);
  return (
    <div className="space-y-1.5">
      <Label className="text-xs">Check for updates</Label>
      <Select value={String(interval)} onValueChange={(v) => onChange(Number(v))} disabled={disabled}>
        <SelectTrigger aria-label="Check for updates">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {CHECK_INTERVALS.map((i) => (
            <SelectItem key={i.value} value={String(i.value)}>
              {i.label}
            </SelectItem>
          ))}
          {!offered && <SelectItem value={String(interval)}>Every {Math.round(interval / 3600)} hours</SelectItem>}
        </SelectContent>
      </Select>
    </div>
  );
}

function TrustNotice({ k }: { k: Knowledge }) {
  const state = trustState(k);
  if (state === "trusted") return null;
  if (state === "never") {
    const untrusted = k.connections.map((c) => c.name);
    return (
      <Alert variant="warning">
        <AlertTitle>No trusted connection</AlertTitle>
        <AlertDescription>
          Nothing is imported until one of this catalog's connections is trusted.
          {untrusted.length > 0 && (
            <>
              {" "}
              <code>{untrusted.join(", ")}</code> {untrusted.length === 1 ? "is" : "are"} untrusted.
            </>
          )}{" "}
          Set trust on the connection.
        </AlertDescription>
      </Alert>
    );
  }
  const loading = k.automations.filter((a) => a.kind === "library" && a.loaders && Object.keys(a.loaders).length > 0);
  return (
    <Alert variant="warning">
      <AlertTitle>Trust removed</AlertTitle>
      <AlertDescription>
        No connection of this catalog is trusted any more, so its pages and templates are no longer shown to anyone.
        {loading.map((a) => (
          <span key={a.name}>
            {" "}
            Automations loading <code>{automationName(k.catalog, a)}</code> keep running the version they load.
          </span>
        ))}{" "}
        No automation can start loading a {k.vendor || k.catalog} library until a connection is trusted again.
      </AlertDescription>
    </Alert>
  );
}

function Connections({ k }: { k: Knowledge }) {
  if (k.connections.length === 0) return null;
  return (
    <div className="space-y-1.5">
      <h4 className="text-sm font-medium">Trusted connections</h4>
      <ul className="space-y-1 text-sm">
        {k.connections.map((c) => (
          <li key={c.name} className="flex flex-wrap items-center gap-2">
            <code>{c.name}</code>
            {c.trusted ? (
              <Badge variant="success">Trusted</Badge>
            ) : (
              <>
                <Badge variant="muted">Untrusted</Badge>
                <span className="text-xs text-muted-foreground">not counted</span>
              </>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}

function CheckLine({ k, isReadOnly }: { k: Knowledge; isReadOnly: boolean }) {
  const action = useKnowledgeAction();
  const [message, setMessage] = useState<string | null>(null);
  const onCheck = async () => {
    setMessage(null);
    try {
      await action.mutateAsync({ catalogID: k.catalog, input: "check" });
    } catch (e) {
      setMessage(e instanceof Error ? e.message : "The check did not run.");
    }
  };
  const result = k.last_result === "unchanged" ? "unchanged" : k.last_result;
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-3">
        {!isReadOnly && (
          <Button type="button" variant="outline" size="sm" onClick={onCheck} disabled={action.isPending}>
            <RefreshCw /> Check now
          </Button>
        )}
        {k.last_checked_at && k.last_result !== "failed" && (
          <span className="text-xs text-muted-foreground">
            Checked {when(k.last_checked_at)}: {result}
          </span>
        )}
      </div>
      {k.last_result === "failed" && (
        <Alert variant="destructive">
          <AlertTitle>Last check failed, {when(k.last_checked_at)}</AlertTitle>
          <AlertDescription>
            {k.last_error}{" "}
            {k.last_applied_at
              ? `The copy imported ${when(k.last_applied_at)} keeps serving.`
              : "Nothing from it was applied."}
          </AlertDescription>
        </Alert>
      )}
      {message && (
        <Alert variant="destructive" role="alert">
          <AlertDescription>{message}</AlertDescription>
        </Alert>
      )}
    </div>
  );
}

function pageStatus(p: KnowledgePageView) {
  if (p.hidden) return <Badge variant="muted">Hidden</Badge>;
  if (p.status === "held") return <Badge variant="warning">Held</Badge>;
  if (p.status === "skipped") return <Badge variant="muted">Skipped</Badge>;
  return <Badge variant="success">Serving</Badge>;
}

function Pages({ k, isReadOnly }: { k: Knowledge; isReadOnly: boolean }) {
  const visibility = useVendorPageVisibility();
  const reach = k.connections.filter((c) => c.trusted).map((c) => c.name);
  return (
    <div className="space-y-1.5">
      <h4 className="text-sm font-medium">Pages</h4>
      <p className="text-xs text-muted-foreground">
        Read-only.{" "}
        {reach.length > 0 ? (
          <>
            Shown only to people whose persona reaches <code>{reach.join(", ")}</code>.
          </>
        ) : (
          "Shown to nobody while no connection is trusted."
        )}
      </p>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Page</TableHead>
            <TableHead>Version</TableHead>
            <TableHead>Status</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {k.pages.map((p) => (
            <TableRow key={p.slug}>
              <TableCell>
                <code className="text-xs">
                  {k.catalog}/{p.slug}
                </code>
                {p.title && <span className="ml-2 text-sm">{p.title}</span>}
                {p.slug === k.entry && (
                  <Badge variant="info" className="ml-2">
                    Entry page
                  </Badge>
                )}
              </TableCell>
              <TableCell>{p.version || "—"}</TableCell>
              <TableCell>
                <div className="flex flex-wrap items-center gap-2">
                  {pageStatus(p)}
                  {p.reason && <span className="text-xs text-muted-foreground">{p.reason}</span>}
                  {p.hidden && !isReadOnly && (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={visibility.isPending}
                      onClick={() => visibility.mutate({ catalogID: k.catalog, input: { slug: p.slug, action: "restore" } })}
                    >
                      Restore
                    </Button>
                  )}
                </div>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

function automationStatus(a: KnowledgeAutomationView) {
  if (a.status === "skipped") return <Badge variant="muted">Skipped</Badge>;
  if (a.status === "held") return <Badge variant="warning">Held</Badge>;
  return <Badge variant="success">Imported</Badge>;
}

function Automations({ k }: { k: Knowledge }) {
  return (
    <div className="space-y-1.5">
      <h4 className="text-sm font-medium">Automations</h4>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Automation</TableHead>
            <TableHead>Kind</TableHead>
            <TableHead>Status</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {k.automations.map((a) => (
            <TableRow key={`${a.kind}:${a.name}`}>
              <TableCell>
                <code className="text-xs">{automationName(k.catalog, a)}</code>
              </TableCell>
              <TableCell>
                {a.kind === "library" ? `Library${a.version ? `, version ${a.version}` : ""}` : "Template"}
              </TableCell>
              <TableCell>
                <div className="flex flex-wrap items-center gap-2">
                  {automationStatus(a)}
                  {a.reason && <span className="text-xs text-muted-foreground">{a.reason}</span>}
                  {olderLoaders(a).map((l) => (
                    <span key={l} className="text-xs text-muted-foreground">
                      {l}
                    </span>
                  ))}
                </div>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

function History({ k }: { k: Knowledge }) {
  return (
    <div className="space-y-1.5">
      <h4 className="text-sm font-medium">History</h4>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>When</TableHead>
            <TableHead>What</TableHead>
            <TableHead>By</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {k.history.map((c) => (
            <TableRow key={c.id}>
              <TableCell className="whitespace-nowrap">{new Date(c.created_at).toLocaleString()}</TableCell>
              <TableCell>{changeSummary(c)}</TableCell>
              <TableCell>{changeBy(c)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}
