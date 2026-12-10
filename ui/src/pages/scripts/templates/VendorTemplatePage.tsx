import { useEffect, useState } from "react";
import { goBack } from "@/lib/goBack";
import { AlertTriangle, ArrowRight } from "lucide-react";

import { SCRIPT_NAME_RE } from "@/api/portal/hooks/scriptRename";
import { type VendorTemplate, useUseVendorTemplate, useVendorTemplate } from "@/api/portal/hooks/vendorTemplates";
import { PageHeader } from "@/components/patterns/PageHeader";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { cn } from "@/lib/utils";

// VendorTemplatePage is one vendor template (#2880): what it touches, with
// every step that reaches outside its catalog flagged, and Use this, which
// saves a copy the reader owns through the same checks as any save.

/** catalogParam is the template's parameter naming one of its catalog's connections. */
export function catalogParam(t: VendorTemplate) {
  return t.params.find((p) => p.ui && (p.ui as { connection?: string }).connection === "catalog");
}

export function VendorTemplatePage({
  catalog,
  name,
  onNavigate,
}: {
  catalog: string;
  name: string;
  onNavigate: (path: string) => void;
}) {
  const { data: t, isLoading, isError } = useVendorTemplate(catalog, name);
  if (isLoading) return <p className="text-sm text-muted-foreground">Loading...</p>;
  if (isError || !t) {
    return (
      <Alert variant="destructive">
        <AlertDescription>This template was not found, or its catalog has no trusted connection you reach.</AlertDescription>
      </Alert>
    );
  }
  return (
    <div className="space-y-4">
      <PageHeader
        backLabel="Automations"
        onBack={() => goBack(onNavigate, "/automations")}
        title={t.name}
        subtitle={`From ${t.vendor || t.catalog}`}
      />
      {t.description && <p className="max-w-3xl text-muted-foreground">{t.description}</p>}
      <Touches t={t} />
      <UseForm t={t} onNavigate={onNavigate} />
    </div>
  );
}

function Touches({ t }: { t: VendorTemplate }) {
  const outside = new Set(t.outside);
  const vendor = t.vendor || t.catalog;
  return (
    <SectionCard title="What it touches">
      <div className="space-y-3">
        {!t.flow.ok || t.flow.nodes.length === 0 ? (
          <p className="text-sm text-muted-foreground">Nothing could be drawn from this template's source.</p>
        ) : (
          <ol className="space-y-1.5">
            {t.flow.nodes.map((n) => (
              <li
                key={n.id}
                className={cn(
                  "flex flex-wrap items-center gap-2 rounded-md border px-3 py-2 text-sm",
                  outside.has(n.id) && "border-amber-500/60 bg-amber-500/5",
                )}
              >
                <code>{n.title}</code>
                {n.subtitle && <span className="text-muted-foreground">{n.subtitle}</span>}
                {outside.has(n.id) && (
                  <Badge variant="warning">
                    <AlertTriangle /> Outside {vendor}
                  </Badge>
                )}
                <ArrowRight className="ml-auto size-3 text-muted-foreground" aria-hidden />
              </li>
            ))}
          </ol>
        )}
        {outside.size > 0 && (
          <Alert variant="warning">
            <AlertTitle>Reaches outside its catalog</AlertTitle>
            <AlertDescription>
              {outside.size === 1 ? "One step reaches" : `${outside.size} steps reach`} a connection or data outside{" "}
              {vendor}'s catalog. Check that this is where you want that data to go.
            </AlertDescription>
          </Alert>
        )}
      </div>
    </SectionCard>
  );
}

/** useCopyForm holds Use this: the copy's name, the catalog connection it
 * offers, and the save gate's refusal. */
function useCopyForm(t: VendorTemplate, onNavigate: (path: string) => void) {
  const use = useUseVendorTemplate();
  const param = catalogParam(t);
  const [copyName, setCopyName] = useState(t.name);
  const [connection, setConnection] = useState(t.connections[0] ?? "");
  const [refusal, setRefusal] = useState<string | null>(null);
  useEffect(() => setConnection(t.connections[0] ?? ""), [t.connections]);
  const trimmed = copyName.trim();
  const nameProblem = trimmed && !SCRIPT_NAME_RE.test(trimmed) ? "Use lowercase letters, digits, hyphens and underscores." : "";
  const onCreate = async () => {
    setRefusal(null);
    try {
      const made = await use.mutateAsync({ catalog: t.catalog, template: t.name, name: trimmed, connection });
      onNavigate(`/automations/${encodeURIComponent(made.id)}`);
    } catch (e) {
      setRefusal(e instanceof Error ? e.message : "The automation was not created.");
    }
  };
  return {
    param, copyName, setCopyName, connection, setConnection, refusal, nameProblem, onCreate,
    ready: trimmed !== "" && nameProblem === "" && (!param || connection !== "") && !use.isPending,
  };
}

function UseForm({ t, onNavigate }: { t: VendorTemplate; onNavigate: (path: string) => void }) {
  const f = useCopyForm(t, onNavigate);
  const vendor = t.vendor || t.catalog;
  return (
    <SectionCard title="Use this template">
      <div className="max-w-xl space-y-3">
        <div className="space-y-1">
          <Label htmlFor="template-copy-name">Name</Label>
          <Input
            id="template-copy-name"
            value={f.copyName}
            onChange={(e) => f.setCopyName(e.target.value)}
            aria-invalid={f.nameProblem !== ""}
            autoComplete="off"
          />
          {f.nameProblem && <p className="text-xs text-destructive">{f.nameProblem}</p>}
        </div>
        {f.param && (
          <ConnectionField vendor={vendor} connections={t.connections} value={f.connection} onChange={f.setConnection} />
        )}
        <p className="text-sm text-muted-foreground">
          The copy is yours. It is checked like any automation you save, and it runs as you.
        </p>
        {f.refusal && (
          <Alert variant="destructive" role="alert">
            <AlertDescription>{f.refusal}</AlertDescription>
          </Alert>
        )}
        <div className="flex gap-2">
          <Button type="button" variant="outline" onClick={() => onNavigate("/automations")}>
            Cancel
          </Button>
          <Button type="button" onClick={f.onCreate} disabled={!f.ready}>
            Create automation
          </Button>
        </div>
      </div>
    </SectionCard>
  );
}

function ConnectionField({
  vendor,
  connections,
  value,
  onChange,
}: {
  vendor: string;
  connections: string[];
  value: string;
  onChange: (v: string) => void;
}) {
  return (
    <div className="space-y-1">
      <Label>{vendor} connection</Label>
      <Select value={value} onValueChange={onChange}>
        <SelectTrigger aria-label={`${vendor} connection`}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {connections.map((c) => (
            <SelectItem key={c} value={c}>
              {c}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <p className="text-xs text-muted-foreground">Only this catalog's connections you reach.</p>
    </div>
  );
}
