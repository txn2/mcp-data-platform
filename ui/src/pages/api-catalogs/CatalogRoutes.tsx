import { lazyPage } from "@/components/layout/lazyPage";
import { CATALOG_ROUTE } from "@/lib/portalRoutes";
import { CatalogsPage } from "./CatalogsPage";

const CatalogPage = lazyPage(() => import("./CatalogPage").then((m) => ({ default: m.CatalogPage })));

interface Props {
  route: string;
  currentPath: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
}

/** The addresses under API catalogs: the list, and one catalog with its parts. */
export function CatalogRoutes({ route, currentPath, onNavigate }: Props) {
  if (route === "/admin/api-catalogs") return <CatalogsPage currentPath={currentPath} onNavigate={onNavigate} />;
  const [, id, part, description] = CATALOG_ROUTE.exec(route) ?? [];
  if (!id) return null;
  return <CatalogPage key={id} id={decodeURIComponent(id)} part={part?.split("/")[0]} description={description && decodeURIComponent(description)} onNavigate={onNavigate} />;
}
