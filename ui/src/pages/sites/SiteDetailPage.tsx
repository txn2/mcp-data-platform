import { useState, type ComponentType, type ReactNode } from "react";
import { goBack, useBackLabel, usePlaceName } from "@/lib/goBack";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { ItemProjectsLine } from "@/components/projects/ItemProjectsLine";
import { Globe } from "lucide-react";
import { DEV_ENVIRONMENT, branchEnded, canChange, useSite, type Site } from "@/api/portal/hooks/sites";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import type { SITE_TABS } from "@/lib/portalRoutes";
import { SiteAccessTab } from "./SiteAccess";
import { BranchBanner, NewBranchDialog, SiteBranchReleaseTab, SiteBranchesTab } from "./SiteBranches";
import { BranchStepsCard } from "./SiteBranchSteps";
import { ApplicationLink } from "./SiteParts";
import { SiteDomainsTab } from "./SiteDomains";
import { DeleteSiteDialog, EditSiteDialog } from "./SiteEditDialogs";
import { SiteEnvironmentsTab } from "./SiteEnvironments";
import { SiteFilesTab } from "./SiteFiles";
import { SiteMediaTab } from "./SiteMedia";
import { SiteHistoryTab } from "./SiteHistory";
import { ImportWebsiteDialog } from "./SiteCopy";
import { NewSiteFromDialog } from "./SiteNewFrom";
import { SiteReleasesTab } from "./SiteReleases";
import { SiteTrafficTab } from "./SiteTraffic";
import { bareAddress, day } from "./siteFormat";

export type SiteTab = (typeof SITE_TABS)[number];

const TAB_LABELS: Record<SiteTab, string> = {
  environments: "Environments",
  files: "Files",
  media: "Content",
  releases: "Releases",
  branches: "Branches",
  release: "Release",
  traffic: "Traffic",
  access: "Access",
  domains: "Domains",
  history: "History",
};

// SiteDetailPage is one site (#2559). The Access tab shows only to someone who
// manages the site, because who has access is theirs to know.
export function SiteDetailPage({ site, tab, onNavigate }: { site: string; tab: SiteTab; onNavigate: (path: string) => void }) {
  const { data, isLoading, error } = useSite(site);
  const [dialog, setDialog] = useState<SiteDialog>(null);
  const back = () => goBack(onNavigate, "/sites");
  const backLabel = useBackLabel("Sites");
  usePlaceName(data?.name);
  if (isLoading) return <p className="text-sm text-muted-foreground">Loading…</p>;
  if (error || !data) {
    return (
      <div className="space-y-4">
        <PageHeader backLabel={backLabel} onBack={back} icon={Globe} title="Site" />
        <Alert variant="destructive">
          <AlertDescription>{error?.message ?? "This site could not be loaded."}</AlertDescription>
        </Alert>
      </div>
    );
  }
  const tabs = (Object.keys(TAB_LABELS) as SiteTab[]).filter((t) => shows(t, data));
  return (
    <div className="space-y-4">
      <PageHeader backLabel={backLabel} onBack={back} icon={Globe} title={data.name} subtitle={data.description} actions={<SiteActions site={data} onOpen={setDialog} />} />
      <BranchBanner site={data} onNavigate={onNavigate} />
      <Facts site={data} onNavigate={onNavigate} />
      <ItemProjectsLine kind="site" id={data.name} name={data.name} onNavigate={onNavigate} />
      <Tabs value={tab} onValueChange={(t) => onNavigate(`/sites/${encodeURIComponent(data.name)}/${t}`)}>
        <TabsList>
          {tabs.map((t) => (
            <TabsTrigger key={t} value={t}>
              {TAB_LABELS[t]}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>
      <TabBody site={data} tab={tab} onNavigate={onNavigate} />
      <SiteDialogs site={data} dialog={dialog} onClose={() => setDialog(null)} onDeleted={back} onNavigate={onNavigate} />
    </div>
  );
}

// shows says who sees a tab: Access and Content (#2591) are for whoever manages
// the site, and Files (#2590) for whoever can open dev, its tree. Branches and
// Release (#2893) are managers' too: a branch has the second, and every other
// site the first, since a branch is never branched.
function shows(tab: SiteTab, site: Site): boolean {
  if (tab === "access" || tab === "media") return site.permissions.manage;
  if (tab === "branches") return site.permissions.manage && !site.branch;
  if (tab === "release") return !!site.branch && (site.permissions.manage || branchEnded(site));
  if (tab === "files") return site.permissions.manage || site.environments.some((e) => e.name === DEV_ENVIRONMENT);
  return true;
}

type SiteDialog = "branch" | "new" | "import" | "edit" | "delete" | null;

function SiteActions({ site, onOpen }: { site: Site; onOpen: (d: SiteDialog) => void }) {
  const p = site.permissions;
  if (!p.manage) return null;
  return (
    <div className="flex flex-wrap gap-2">
      {!site.branch && (
        <Button size="sm" variant="outline" onClick={() => onOpen("branch")}>
          New branch
        </Button>
      )}
      <Button size="sm" variant="outline" onClick={() => onOpen("new")}>
        New site from this
      </Button>
      {canChange(site) && (
        <Button size="sm" variant="outline" onClick={() => onOpen("import")}>
          Import a website
        </Button>
      )}
      {p.own && (
        <Button size="sm" variant="outline" onClick={() => onOpen("edit")}>
          Edit
        </Button>
      )}
      {p.delete && (
        <Button size="sm" variant="outline" onClick={() => onOpen("delete")}>
          Delete
        </Button>
      )}
    </div>
  );
}

const TAB_BODY: Record<SiteTab, ComponentType<{ site: Site; onNavigate: (path: string) => void }>> = {
  environments: SiteEnvironmentsTab,
  files: SiteFilesTab,
  media: SiteMediaTab,
  releases: SiteReleasesTab,
  branches: SiteBranchesTab,
  release: SiteBranchReleaseTab,
  access: SiteAccessTab,
  domains: SiteDomainsTab,
  history: SiteHistoryTab,
  traffic: SiteTrafficTab,
};

function TabBody({ site, tab, onNavigate }: { site: Site; tab: SiteTab; onNavigate: (path: string) => void }) {
  if (!shows(tab, site)) return null;
  const Body = TAB_BODY[tab];
  if (tab !== "environments") return <Body site={site} onNavigate={onNavigate} />;
  // The steps of an open branch stand on its first tab too (#3083).
  return (
    <div className="space-y-4">
      <BranchStepsCard site={site} />
      <Body site={site} onNavigate={onNavigate} />
      <AttributesCard kind="site" id={site.name} onNavigate={onNavigate} />
    </div>
  );
}

function SiteDialogs({ site, dialog, onClose, onDeleted, onNavigate }: { site: Site; dialog: SiteDialog; onClose: () => void; onDeleted: () => void; onNavigate: (path: string) => void }) {
  if (dialog === "branch") return <NewBranchDialog site={site} onClose={onClose} onNavigate={onNavigate} />;
  if (dialog === "new") return <NewSiteFromDialog site={site} onClose={onClose} onNavigate={onNavigate} />;
  if (dialog === "import") return <ImportWebsiteDialog site={site} onClose={onClose} />;
  if (dialog === "edit") return <EditSiteDialog site={site} onClose={onClose} />;
  if (dialog === "delete") return <DeleteSiteDialog site={site} onClose={onClose} onDeleted={onDeleted} />;
  return null;
}

function Facts({ site, onNavigate }: { site: Site; onNavigate: (path: string) => void }) {
  const domains = site.domains.map((d) => d.hostname).join(", ");
  const facts: [string, string, boolean?][] = [
    ["Owner", site.owner_email],
    ["Production address", site.address ? bareAddress(site.address) : "None", true],
    ["Domains", domains || "None"],
    ["Created", `${day(site.created_at)} by ${site.created_by}`],
  ];
  const apps = site.applications ?? [];
  return (
    <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
      {facts.slice(0, 1).map(([k, v]) => (
        <Fact key={k} label={k}>
          {v}
        </Fact>
      ))}
      {apps.length > 0 && (
        <Fact label={apps.length === 1 ? "Application" : "Applications"}>
          {apps.map((a, i) => (
            <span key={a.id} data-testid={`site-application-${a.name}`}>
              {i > 0 && ", "}
              <ApplicationLink name={a.name} onNavigate={onNavigate} />{" "}
              <span className="text-muted-foreground">({a.environments.join(", ")})</span>
            </span>
          ))}
        </Fact>
      )}
      {facts.slice(1).map(([k, v, mono]) => (
        <Fact key={k} label={k} mono={mono}>
          {v}
        </Fact>
      ))}
    </dl>
  );
}

function Fact({ label, mono, children }: { label: string; mono?: boolean; children: ReactNode }) {
  return (
    <div>
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className={`break-words text-sm ${mono ? "font-mono" : ""}`}>{children}</dd>
    </div>
  );
}
