import { useEffect, useMemo } from "react";
import { ListFilters, useProjectListing, type ProjectListing } from "@/components/projects/ProjectListing";
import { withProjectParam } from "@/components/projects/projectParam";
import { ProjectScopedList } from "@/components/projects/ProjectScopedList";
import { useAuthStore } from "@/stores/auth";
import { usePersonas } from "@/api/admin/hooks";
import { FileManager } from "./browser/FileManager";
import { isPlatformAdmin } from "./scopes";

interface Props {
  admin?: boolean;
  /**
   * The in-app location the shell is showing, query string included. The
   * top-level folder and the folder in view are read out of it (#1530), so a
   * reload, a Back, and a pasted link all land on the same place.
   */
  location: string;
  onNavigate?: (path: string, opts?: { replace?: boolean }) => void;
}

/**
 * The Resources page: a file manager over every folder the caller can read
 * (#1872). The same page serves the portal and the admin section; the admin
 * one adds a People folder and a Last read column. Filtered to a project or
 * by attributes (#3157), it lists the files and folders found instead.
 */
export function ResourcesPage({ admin = false, location, onNavigate }: Props) {
  const user = useAuthStore((s) => s.user);
  // The deployment's persona list, fetched for a platform administrator only:
  // their authority covers every persona, and their own claims name only the
  // personas they belong to (#1527). Everyone else's personas come from their
  // claims.
  const { data: personaData } = usePersonas(isPlatformAdmin(user));
  const personaNames = useMemo(() => (personaData?.personas ?? []).map((p) => p.name), [personaData]);
  const listing = useProjectListing("resource", NO_IDS);
  // A folder found by a filter opens on this same page, at an address without the filter.
  const { reread } = listing;
  useEffect(reread, [reread, location]);
  const open = onNavigate ?? STAY;
  const basePath = admin ? "/admin/resources" : "/resources";
  // In no project narrows every folder the reader opens, so its address goes with them.
  const unlinked = listing.param.project === "none";
  const keepFilter = (path: string) => {
    const [at = "", search = ""] = path.split("?");
    return unlinked && (at === basePath || at.startsWith(`${basePath}/lib/`)) ? at + withProjectParam(search, listing.param) : path;
  };
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-2">
        <ListFilters kind="resource" listing={listing} />
      </div>
      {listing.scoped ? (
        <ProjectScopedList
          kind="resource"
          also="resource_folder"
          listing={listing}
          noun="files and folders"
          one="file or folder"
          onNavigate={open}
          own={<ProjectFolder listing={listing} onNavigate={open} />}
        />
      ) : (
        <FileManager
          admin={admin}
          user={user}
          personaNames={personaNames}
          basePath={basePath}
          location={location}
          onNavigate={onNavigate && ((path, opts) => onNavigate(keepFilter(path), opts))}
          unlinkedOnly={unlinked}
          filtersAbove
        />
      )}
    </div>
  );
}

const NO_IDS: string[] = [];
const STAY = () => undefined;

/** ProjectFolder opens the folder of files a project keeps itself. */
function ProjectFolder({ listing, onNavigate }: { listing: ProjectListing; onNavigate: (path: string) => void }) {
  const { project } = listing.param;
  if (project === "none") return null;
  return (
    <p className="text-sm">
      <button type="button" className="text-primary hover:underline" onClick={() => onNavigate(`/projects/${encodeURIComponent(project)}/resources`)}>
        Files kept in {listing.name}
      </button>
    </p>
  );
}
