import { lazyPage } from "@/components/layout/lazyPage";
import { ScratchTablesPage } from "./ScratchTablesPage";
import { LIST, RECONCILE, type Navigate } from "./words";

const TablePage = lazyPage(() => import("./page/TablePage").then((m) => ({ default: m.TablePage })));
const ReconcilePage = lazyPage(() => import("./reconcile/ReconcilePage").then((m) => ({ default: m.ReconcilePage })));

/** The addresses of scratch tables: the list, the comparison for administrators, and one table. */
export function ScratchTableRoutes({ route, currentPath, onNavigate }: { route: string; currentPath: string; onNavigate: Navigate }) {
  if (route === RECONCILE) return <ReconcilePage currentPath={currentPath} onNavigate={onNavigate} />;
  const id = route.slice(LIST.length + 1).split("/")[0];
  return id ? <TablePage key={id} id={decodeURIComponent(id)} onNavigate={onNavigate} /> : <ScratchTablesPage currentPath={currentPath} onNavigate={onNavigate} />;
}
