import { useState } from "react";
import { Pencil } from "lucide-react";

import { useSaveFileText } from "@/api/portal/hooks/filePage";
import { PreviewBody } from "@/components/AssetPreviewBody";
import type { useExpandedView } from "@/components/assetviewer/useExpandedView";
import { ContentCard } from "@/components/reading/ContentCard";
import { Source } from "@/components/reading/Source";
import { TextEditor } from "@/components/reading/TextEditor";
import type { DocAction } from "@/components/renderers/docActions";
import { exceedsSourceLimit, isEditableContent, resolveRenderer, whyNotEdited } from "@/components/renderers/registry";
import { Button } from "@/components/ui/button";
import type { Resource } from "@/api/resources/types";
import { formatBytes } from "@/lib/format";
import type { FileThing } from "./thing";

const MOST_WHY = 300;

const rendererOf = (file: Pick<Resource, "mime_type" | "filename">) => resolveRenderer({ contentType: file.mime_type, fileName: file.filename }).kind;

/** Whether the file is text that can be changed here. */
export const isText = (file: Pick<Resource, "mime_type" | "filename">) => isEditableContent(file.mime_type, file.filename) && rendererOf(file) !== "excalidraw";

/** Text that is shown as it is written has no other side. */
const PLAIN = ["code", "text"];

interface Props {
  thing: FileThing;
  /** The earlier version that is shown. */
  old?: number;
  url: string;
  full: ReturnType<typeof useExpandedView>;
  onDocActions: (actions: DocAction[]) => void;
  /** Opens its text to write in. Left out for someone who only reads it. */
  onWrite?: () => void;
}

function TextButton({ file, large, source, onSource, onWrite }: Pick<Props, "onWrite"> & { file: Resource; large: boolean; source: boolean; onSource: (source: boolean) => void }) {
  if (onWrite) return <Button type="button" variant="outline" reason={whyNotEdited(file.size_bytes)} onClick={onWrite}><Pencil aria-hidden />Edit text</Button>;
  if (!isText(file) || large || PLAIN.includes(rendererOf(file))) return null;
  return <Button type="button" variant="outline" aria-pressed={source} onClick={() => onSource(!source)}>Show {source ? "preview" : "text"}</Button>;
}

/** The file itself: the version that is shown, as a document or as its text. */
export function Content({ thing: { id, file, kind, versions }, old, url, full, onDocActions, onWrite }: Props) {
  const [source, setSource] = useState(false);
  const shown = old ? versions?.find((v) => v.version === old) : undefined;
  const { content_type: type, size_bytes: size } = shown ?? { content_type: file.mime_type, size_bytes: file.size_bytes };
  return (
    <ContentCard name={file.display_name} what={`${kind}, ${formatBytes(size)}`} tool={<TextButton file={file} large={exceedsSourceLimit(type, size, file.filename)} source={source} onSource={setSource} onWrite={onWrite} />} full={full} onDocActions={onDocActions}>
      {(slot) => source
        ? <Source textKey={["resources", id, old ?? file.updated_at]} url={url} name={file.filename} contentType={type} />
        : <PreviewBody key={`${old ?? ""} ${file.updated_at}`} assetId={id} assetName={file.filename} contentType={type} sizeBytes={size} url={url} slot={slot} />}
    </ContentCard>
  );
}

/** Changing the text of the file. Each save is a new version. */
export function FileText({ thing: { id, file }, url, onDownload, onClose }: { thing: FileThing; url: string; onDownload: () => void; onClose: () => void }) {
  const save = useSaveFileText(file);
  return (
    <TextEditor
      textKey={["resources", id]}
      url={url}
      name={file.filename}
      title={file.display_name}
      contentType={file.mime_type}
      sizeBytes={file.size_bytes}
      version={file.updated_at}
      mostWhy={MOST_WHY}
      whenBroken="Items that use this file may not be able to display it."
      onSave={save.mutateAsync}
      onDownload={onDownload}
      onClose={onClose}
    />
  );
}
