import { lazyPage } from "@/components/layout/lazyPage";
import { CONNECTION_ROUTE } from "@/lib/portalRoutes";
import { ConnectionsPage } from "./ConnectionsPage";
import { isKind, PAGE } from "./words";

const AddConnection = lazyPage(() => import("./editor/ConnectionEditor").then((m) => ({ default: m.AddConnection })));
const EditConnection = lazyPage(() => import("./editor/ConnectionEditor").then((m) => ({ default: m.EditConnection })));
const ConnectionPage = lazyPage(() => import("./ConnectionPage").then((m) => ({ default: m.ConnectionPage })));

interface Props {
  route: string;
  currentPath: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
}

/** The addresses under Connections: the list, one connection with its parts, and the editor. */
export function ConnectionRoutes({ route, currentPath, onNavigate }: Props) {
  if (route === `${PAGE}/new`) return <AddConnection currentPath={currentPath} onNavigate={onNavigate} />;
  if (route === PAGE) return <ConnectionsPage currentPath={currentPath} onNavigate={onNavigate} />;
  const [, kind, name, part] = CONNECTION_ROUTE.exec(route) ?? [];
  if (!kind || !name) return null;
  const at = { kind: decodeURIComponent(kind), name: decodeURIComponent(name) };
  if (part === "edit" && isKind(at.kind)) return <EditConnection key={`${kind}/${name}`} kind={at.kind} name={at.name} onNavigate={onNavigate} />;
  return <ConnectionPage key={`${kind}/${name}`} {...at} part={part} currentPath={currentPath} onNavigate={onNavigate} />;
}
