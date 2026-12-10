import type { ProducedTargetKind } from "@/api/portal/hooks/producers";
import { goBack } from "@/lib/goBack";
import { MyScriptsPage } from "./MyScriptsPage";
import { ScriptDetailPage } from "./ScriptDetailPage";
import { sectionOf } from "./producedPaths";
import { VendorTemplatePage } from "./templates/VendorTemplatePage";

// PortalScriptRoutes is the portal's script section: the listing, one script,
// and one run of one script. It owns its own route matching so the shell
// composes the section rather than each of its pages, which is what keeps the
// shell's route switch from growing a line per page a section gains.

// RUN_ROUTE matches one run of one script, which is the address the
// cross-script Runs listing links to (#1405). A run has no page of its own —
// it is read in the history on its script's page — so this address opens that
// page with the run it named already open.
const RUN_ROUTE = /^\/automations\/([^/]+)\/runs\/([^/]+)$/;

// TEMPLATE_ROUTE is one vendor template (#2880), copied into an automation
// with Use this.
const TEMPLATE_ROUTE = /^\/automations\/templates\/([^/]+)\/([^/]+)$/;

export function PortalScriptRoutes({
  route,
  onNavigate,
}: {
  route: string;
  onNavigate: (path: string) => void;
}) {
  if (route === "/automations") return <MyScriptsPage onNavigate={onNavigate} />;

  const template = route.match(TEMPLATE_ROUTE);
  if (template) {
    return (
      <VendorTemplatePage
        catalog={decodeURIComponent(template[1]!)}
        name={decodeURIComponent(template[2]!)}
        onNavigate={onNavigate}
      />
    );
  }

  const run = route.match(RUN_ROUTE);
  if (run) {
    return (
      <ScriptDetailPage
        scriptId={run[1]!}
        openRunId={run[2]!}
        onNavigate={onNavigate}
        onBack={() => goBack(onNavigate, "/automations")}
        filePath={portalFilePath}
      />
    );
  }

  const detail = route.match(/^\/automations\/([^/]+)$/);
  if (!detail) return null;
  return (
    <ScriptDetailPage
      scriptId={detail[1]!}
      onNavigate={onNavigate}
      onBack={() => goBack(onNavigate, "/automations")}
      filePath={portalFilePath}
    />
  );
}

// portalFilePath is where a file this script produced opens for its owner: the
// reader's own asset and resource libraries, which is where they can open it.
function portalFilePath(kind: ProducedTargetKind, id: string): string {
  return `/${sectionOf(kind)}/${encodeURIComponent(id)}`;
}
