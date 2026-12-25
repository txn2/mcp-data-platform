import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { PanelRight } from "lucide-react";

import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import type { SourceEditorHandle } from "@/components/SourceEditor";
import { Button } from "@/components/ui/button";
import { Loading } from "@/components/ui/say";
import { useElementWidth } from "@/hooks/useElementWidth";
import { endingOf } from "@/lib/file";
import { cn } from "@/lib/utils";
import { baseOf, isPageFile, isTemplate } from "../files/kinds";
import { FilePreview } from "./FilePreview";
import type { TextOfFile } from "./useTextOfFile";

const SourceEditor = lazy(() => import("@/components/SourceEditor").then((m) => ({ default: m.SourceEditor })));

/** From this width the page stands beside its text. */
const BESIDE = 860;

/** Files that a page is drawn from. */
const draws = (path: string) => isPageFile(path) || isTemplate(path) || ["css", "md"].includes(endingOf(path));

interface WorkspaceProps {
  site: string;
  path: string;
  type: string;
  file: TextOfFile;
  may: boolean;
  editor: React.RefObject<SourceEditorHandle | null>;
  /** A line to go to: from the search, or where a page cannot be made. */
  wanted: number;
  onWanted: (line: number) => void;
  onType: (text: string) => void;
  onSave: () => void;
}

export function Workspace({ site, path, type, file, may, editor, wanted, onWanted, onType, onSave }: WorkspaceProps) {
  const box = useRef<HTMLDivElement>(null);
  const wide = useElementWidth(box) >= BESIDE;
  // Only somebody who manages the site may have a page drawn that is not saved.
  const can = may && draws(path);
  const [shown, setShown] = useState<boolean | null>(null);
  const preview = can && (shown ?? wide);
  const [marked, setMarked] = useState<number[]>([]);
  useEffect(() => {
    if (!wanted) return;
    setMarked([wanted]);
    if (!wide) setShown(false);
    editor.current?.goToLine(wanted);
    onWanted(0);
  }, [wanted, wide, editor, onWanted]);
  return (
    <div ref={box} className="grid grid-cols-[minmax(0,1fr)] gap-2">
      {can && <Shows wide={wide} preview={preview} onPreview={setShown} />}
      <div className={cn("grid h-[calc(100dvh-16rem)] min-h-100 overflow-hidden rounded-md border bg-card", wide && preview && "grid-cols-[minmax(0,3fr)_minmax(0,2fr)] divide-x")}>
        {(wide || !preview) && (
          <Suspense fallback={<div className="p-4"><Loading label="Opening the file" /></div>}>
            <SourceEditor ref={editor} fill content={file.text} contentType={type} fileName={baseOf(path)} onChange={onType} readOnly={!may} onSave={onSave} markedLines={marked} />
          </Suspense>
        )}
        {preview && <FilePreview site={site} path={path} text={file.text} dirty={file.dirty} onLine={onWanted} />}
      </div>
    </div>
  );
}

/** Beside the text the preview can be hidden. Where there is room for one, it is one or the other. */
function Shows({ wide, preview, onPreview }: { wide: boolean; preview: boolean; onPreview: (on: boolean) => void }) {
  if (wide) return <Button type="button" variant="link" className="justify-self-end px-1" aria-pressed={preview} onClick={() => onPreview(!preview)}><PanelRight aria-hidden />{preview ? "Hide preview" : "Show preview"}</Button>;
  return <SegmentedControl label="Show" value={preview ? "preview" : "text"} onChange={(v) => onPreview(v === "preview")} options={[{ value: "text", label: "Text", text: "Text" }, { value: "preview", label: "Preview", text: "Preview" }]} />;
}
