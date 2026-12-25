import { PageHeader } from "@/components/patterns/PageHeader";
import type { PageProps } from "@/pages/assets/parts/AssetsFrame";
import { FileBrowser } from "./FileBrowser";

/** Resources (#3349): the files that people, assistants and automations use. */
export function FilesPage({ currentPath, onNavigate, base = "/resources" }: PageProps & { base?: string }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-4">
      <PageHeader title="Resources" subtitle={<p className="max-w-[78ch]">Files for people, assistants and automations to use, such as templates, lists and documents.</p>} />
      <FileBrowser home={{ base }} currentPath={currentPath} onNavigate={onNavigate} fileHref={(id) => `${base}/${encodeURIComponent(id)}`} />
    </div>
  );
}
