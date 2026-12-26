import { useState } from "react";

import { useProjectAbout, type ListedItem } from "@/api/portal/hooks/projectItems";
import { FileBrowser } from "@/pages/resources/files/FileBrowser";
import { useAsked } from "../frame/useAsked";
import { OpenedInside } from "../inside/OpenedInside";
import { useTrail } from "../inside/trail";
import { AddSheet, type Partly } from "../overview/AddSheet";
import { NotAll } from "../overview/NotAll";
import { TakeOutSheet } from "../overview/TakeOutSheet";
import { toProject, type Navigate, type PartProps } from "../words";
import { Linked } from "./Linked";
import { SourceFiles } from "./SourceFiles";

/** A project's own files, what is linked from other libraries, and what webhook sources keep (#3326). */
export function ResourcesPage(props: PartProps) {
  const { project, may, location, onNavigate } = props;
  // A file opens over the folder it was opened from.
  const trail = useTrail(location.split(/[?#]/)[0]!, location, onNavigate);
  if (trail.trail.length) return <OpenedInside project={project.id} may={may} trail={trail} home={{ name: "Resources", icon: "page" }} own={() => false} onNavigate={onNavigate} />;
  return <Files {...props} onFollow={trail.follow} />;
}

const foundWord = (location: string) => new URLSearchParams(location.split("#")[0]!.split("?")[1]).get("q") ?? "";

function Files({ project, may, location, onNavigate, onFollow }: PartProps & { onFollow: Navigate }) {
  const form = useAsked(location, onNavigate);
  const about = useProjectAbout(project.id);
  const [partly, setPartly] = useState<Partly | null>(null);
  const [leaving, setLeaving] = useState<ListedItem | null>(null);
  const { resource: files = 0, resource_folder: folders = 0 } = about.data?.items_hidden ?? {};
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      {partly && <NotAll partly={partly} onHide={() => setPartly(null)} />}
      <OwnFiles project={project.id} location={location} uploading={form.asked === "files" && may.write} onUploading={form.close} onNavigate={onFollow} />
      <Linked project={project} may={may} find={foundWord(location)} hidden={files + folders} onLink={() => form.open("link")} onTakeOut={setLeaving} onNavigate={onFollow} />
      <SourceFiles project={project.id} onTakeOut={setLeaving} onNavigate={onNavigate} />
      {form.asked === "link" && may.write && <AddSheet files project={project} onClose={form.close} onPartly={setPartly} />}
      {leaving && <TakeOutSheet project={project} item={leaving} onClose={() => setLeaving(null)} />}
    </div>
  );
}

/** The file browser of Resources, kept to the folders of this project. */
function OwnFiles({ project, location, ...more }: { project: string; location: string; uploading: boolean; onUploading: () => void; onNavigate: Navigate }) {
  return (
    <section aria-label="Files of this project">
      <FileBrowser {...more} home={{ base: toProject(project, "/resources"), library: `project:${project}` }} currentPath={location} fileHref={(id) => `/resources/${encodeURIComponent(id)}`} />
    </section>
  );
}
