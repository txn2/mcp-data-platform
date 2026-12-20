import { useState } from "react";
import { useBackLabel, usePlaceName } from "@/lib/goBack";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { ItemProjectsLine } from "@/components/projects/ItemProjectsLine";
import { Boxes } from "lucide-react";
import { useApplication, type Application } from "@/api/portal/hooks/applications";
import { useApplicationAddresses } from "@/api/portal/hooks/sites";
import { RoutingCell } from "@/pages/sites/RoutingCell";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useAuthStore } from "@/stores/auth";
import { ApplicationEnvironments } from "./ApplicationEnvironments";
import { ApplicationParts } from "./ApplicationParts";
import { ApplicationReleases } from "./ApplicationReleases";
import { ApplicationSiteParts } from "./ApplicationSiteParts";
import { ApplicationSecrets } from "./ApplicationSecrets";
import { ApplicationVariables } from "./ApplicationVariables";
import { RenameApplicationDialog } from "./RenameApplicationDialog";

// ApplicationDetailPage is one application (#2411): who owns it, the release
// in force, its parts with the versions that release pins, and its releases.
// Everyone signed in reads it; the owner and administrators change its parts;
// releasing, rolling back and exporting are administrators' actions.

interface Props {
  app: string;
  onNavigate: (path: string) => void;
  onBack: () => void;
}

export function ApplicationDetailPage({ app, onNavigate, onBack }: Props) {
  const { data, isLoading, error } = useApplication(app);
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const email = useAuthStore((s) => s.user?.email ?? "");
  const [renaming, setRenaming] = useState(false);
  const backLabel = useBackLabel("Applications");
  usePlaceName(app);

  if (isLoading) {
    return <p className="text-sm text-muted-foreground">Loading…</p>;
  }
  if (error || !data) {
    return (
      <div className="space-y-4">
        <PageHeader backLabel={backLabel} onBack={onBack} icon={Boxes} title="Application" />
        <Alert variant="destructive">
          <AlertDescription>{error?.message ?? "This application could not be loaded."}</AlertDescription>
        </Alert>
      </div>
    );
  }

  const a = data.application;
  const canEdit = isAdmin || isOwner(a, email);
  return (
    <div className="space-y-4">
      <PageHeader
        backLabel={backLabel}
        onBack={onBack}
        icon={Boxes}
        title={a.name}
        subtitle={a.description}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            {canEdit && (
              <Button size="sm" variant="outline" onClick={() => setRenaming(true)}>
                Rename
              </Button>
            )}
            {a.current_release > 0 ? (
              <Badge variant="info">Release {a.current_release}</Badge>
            ) : (
              <Badge variant="muted">Not released</Badge>
            )}
          </div>
        }
      />
      <ItemProjectsLine kind="application" id={a.name} name={a.name} onNavigate={onNavigate} />
      {renaming && (
        <RenameApplicationDialog
          application={a}
          onClose={() => setRenaming(false)}
          // A page opened by the old name would no longer find it; the id stays.
          onRenamed={(id) => id !== app && onNavigate(`/applications/${encodeURIComponent(id)}`)}
        />
      )}
      <ApplicationFacts application={a} migrations={data.migrations} />
      <ApplicationEnvironments detail={data} isAdmin={isAdmin} canEdit={canEdit} />
      <AttributesCard kind="application" id={a.name} onNavigate={onNavigate} />
      <ApplicationVariables detail={data} canEdit={canEdit} />
      <ApplicationSecrets detail={data} canEdit={canEdit} />
      <ApplicationParts detail={data} canEdit={canEdit} isAdmin={isAdmin} onNavigate={onNavigate} />
      <ApplicationSiteParts detail={data} canEdit={canEdit} isAdmin={isAdmin} />
      <ApplicationReleases detail={data} isAdmin={isAdmin} />
    </div>
  );
}

function isOwner(a: Application, email: string): boolean {
  return email !== "" && a.owner_email.toLowerCase() === email.toLowerCase();
}

function ApplicationFacts({
  application: a,
  migrations,
}: {
  application: Application;
  migrations?: { applied: number; pending: number[] };
}) {
  const addresses = useApplicationAddresses(a.name);
  return (
    <dl className="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-3" data-testid="application-facts">
      <Fact label="Owner" value={a.owner_email} />
      {a.connection && <Fact label="Schema" value={`${a.connection} / ${a.schema}`} />}
      {migrations && <Fact label="Migrations" value={String(migrations.applied)} />}
      {addresses.data?.page_origin && <Fact label="Page address" value={addresses.data.page_origin.replace(/^https?:\/\//, "")} />}
      {addresses.data?.page_origin_routing && (
        <div className="min-w-0 sm:col-span-2">
          <dt className="text-xs text-muted-foreground">Page address routing</dt>
          <dd>
            <RoutingCell routing={addresses.data.page_origin_routing} />
          </dd>
        </div>
      )}
      {(addresses.data?.domains.length ?? 0) > 0 && <Fact label="Domains" value={addresses.data!.domains.join(", ")} />}
    </dl>
  );
}

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="truncate">{value}</dd>
    </div>
  );
}
