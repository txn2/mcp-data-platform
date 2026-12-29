import { useState } from "react";
import { Pencil } from "lucide-react";

import { useSaveText } from "@/api/portal/hooks/assetPage";
import { useName } from "@/api/portal/hooks/names";
import type { Asset } from "@/api/portal/types";
import { PreviewBody } from "@/components/AssetPreviewBody";
import type { useExpandedView } from "@/components/assetviewer/useExpandedView";
import { ContentCard } from "@/components/reading/ContentCard";
import { DrawingBar } from "@/components/reading/DrawingBar";
import { Source } from "@/components/reading/Source";
import { TextEditor } from "@/components/reading/TextEditor";
import type { DocAction } from "@/components/renderers/docActions";
import { exceedsSourceLimit, isEditableContent, resolveRenderer, whyNotEdited } from "@/components/renderers/registry";
import { Button } from "@/components/ui/button";
import { formatBytes } from "@/lib/format";
import type { AssetThing } from "./thing";

const MOST_WHY = 500;
const DRAWN = "excalidraw";

const rendererOf = (asset: Pick<Asset, "content_type" | "name">) => resolveRenderer({ contentType: asset.content_type, fileName: asset.name }).kind;

/** What its text is called on a button, or nothing where it has none to change. */
export function textWord(asset: Pick<Asset, "content_type" | "name">): string | undefined {
  if (!isEditableContent(asset.content_type, asset.name) || rendererOf(asset) === DRAWN) return undefined;
  return rendererOf(asset) === "html" ? "HTML" : "text";
}

export const editText = (word?: string) => (word === "HTML" ? "Edit HTML" : "Edit text");

/** What the reader goes back to from the text. */
const shownAs = (asset: AssetThing["asset"]) => ({ html: "the page", jsx: "the page", csv: "the table" })[rendererOf(asset) as "html"] ?? "the document";
/** Text that is shown as it is written has no other side. */
const PLAIN = ["code", "text"];

interface Props {
  thing: AssetThing;
  old?: number;
  url: string;
  full: ReturnType<typeof useExpandedView>;
  onDocActions: (actions: DocAction[]) => void;
  /** Opens its text to write in. Left out for someone who only reads it. */
  onWrite?: () => void;
}

/** Writes in the text, or shows it to somebody who only reads. */
function TextButton({ asset, large, source, onSource, onWrite }: Pick<Props, "onWrite"> & { asset: AssetThing["asset"]; large: boolean; source: boolean; onSource: (source: boolean) => void }) {
  const word = textWord(asset);
  if (onWrite) return <Button type="button" variant="outline" reason={whyNotEdited(asset.size_bytes)} onClick={onWrite}><Pencil aria-hidden />{editText(word)}</Button>;
  if (!word || large || PLAIN.includes(rendererOf(asset))) return null;
  return <Button type="button" variant="outline" aria-pressed={source} onClick={() => onSource(!source)}>Show {source ? shownAs(asset) : word}</Button>;
}

/** The asset itself: the version that is shown, as a document or as its text. */
export function Content({ thing, old, url, full, onDocActions, onWrite }: Props) {
  const { id, asset, kind, can, versions } = thing;
  const [source, setSource] = useState(false);
  const [draft, setDraft] = useState<string>();
  const save = useSaveText(id);
  const version = old ?? asset.current_version;
  const shown = versions?.find((v) => v.version === version);
  const { content_type: type, size_bytes: size } = (old && shown) || asset;
  const drawn = can && !old && rendererOf(asset) === DRAWN;
  const tool = <TextButton asset={asset} large={exceedsSourceLimit(type, size, asset.name)} source={source} onSource={setSource} onWrite={onWrite} />;
  const key = ["asset-content", id, version];
  return (
    <ContentCard name={asset.name} what={`${kind}, ${formatBytes(size)}`} tool={tool} full={full} onDocActions={onDocActions}>
      {(slot) => (
        <>
          {draft !== undefined && <DrawingBar mostWhy={MOST_WHY} onSave={(why) => save.mutateAsync({ text: draft, why, from: asset.current_version }).then(() => setDraft(undefined))} onDiscard={() => setDraft(undefined)} />}
          {source
            ? <Source textKey={key} url={url} name={asset.name} contentType={type} />
            : <PreviewBody key={`${version} ${drawn ? String(draft === undefined) : ""}`.trim()} assetId={id} assetName={asset.name} contentType={type} sizeBytes={size} url={url} draft={draft} onEdit={drawn ? setDraft : undefined} slot={slot} />}
        </>
      )}
    </ContentCard>
  );
}

/** Changing the text of the asset. Each save is a new version. */
export function AssetText({ thing, url, onDownload, onClose }: { thing: AssetThing; url: string; onDownload: () => void; onClose: () => void }) {
  const { id, asset, mine, pinned } = thing;
  const save = useSaveText(id);
  const owner = useName(asset.owner_email) || asset.owner_email;
  const about = pinned ? `Readers will continue to see version ${pinned} after you save.` : mine ? undefined : `${owner} owns this asset. Everyone who can open the asset sees your changes after you save.`;
  return (
    <TextEditor
      textKey={["asset-content", id]}
      url={url}
      name={asset.name}
      contentType={asset.content_type}
      sizeBytes={asset.size_bytes}
      version={asset.current_version}
      mostWhy={MOST_WHY}
      about={about}
      whenBroken="People who open this asset may see an error or an empty page."
      onSave={save.mutateAsync}
      onDownload={onDownload}
      onClose={onClose}
    />
  );
}
