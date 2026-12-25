import { lazyPage } from "@/components/layout/lazyPage";
import type { ToolTab } from "@/lib/toolPath";
import { ToolsPage } from "./ToolsPage";

const ToolPage = lazyPage(() => import("./ToolPage").then((m) => ({ default: m.ToolPage })));

const ONE = /^\/admin\/tools\/([^/]+)(?:\/(try|activity|enrichment|visibility))?$/;

/** The addresses under Tools: the list, and one tool with its tabs. */
export function ToolRoutes({ route, currentPath, onNavigate }: { route: string; currentPath: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  const [, name, tab = "overview"] = ONE.exec(route) ?? [];
  if (!name) return <ToolsPage currentPath={currentPath} onNavigate={onNavigate} />;
  return <ToolPage key={name} name={decodeURIComponent(name)} tab={tab as ToolTab} currentPath={currentPath} onNavigate={onNavigate} />;
}
