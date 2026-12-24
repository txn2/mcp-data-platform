import { useMemo, type ReactNode } from "react";
import CodeMirror from "@uiw/react-codemirror";
import { EditorView } from "@codemirror/view";
import { useWrap, WrapButton } from "@/components/ui/code";
import { useCopyText } from "@/components/ui/document-parts";
import { useViewerPlace, ViewerEmpty, ViewerFrame } from "@/components/ui/viewer";
import { codeMirrorExtensions } from "@/lib/codemirror";
import { editorLook } from "@/lib/documentLook";
import { plural } from "@/lib/values";
import type { CodeLanguage } from "./registry";
import { languageForContentType } from "./registry";

interface CodeRendererProps {
  content: string;
  /** Explicit language; falls back to the one the registry derives. */
  language?: CodeLanguage;
  contentType?: string;
  fileName?: string;
  /** Another way to see the same file, before the other tools. */
  lead?: ReactNode;
}

/** Code to read, with its colors, line numbers and parts that fold. */
export function CodeRenderer({ content, language, contentType, fileName, lead }: CodeRendererProps) {
  const wrapping = useWrap();
  const { fill } = useViewerPlace();
  const name = fileName || "Text";
  const copy = useCopyText(content, name);
  const resolved = language ?? (contentType ? languageForContentType(contentType, fileName) : undefined);
  const extensions = useMemo(() => {
    const base = [...codeMirrorExtensions(resolved), editorLook(), EditorView.contentAttributes.of({ "aria-label": `${name}, text`, "aria-readonly": "true", tabindex: "0" })];
    return wrapping.wrap ? [...base, EditorView.lineWrapping] : base;
  }, [resolved, wrapping.wrap, name]);
  if (content === "") return <ViewerFrame name={name} tools={lead}><ViewerEmpty /></ViewerFrame>;
  // In a window the text is as high as the window, in a page as high as it needs, to a limit.
  const room = fill
    ? { body: "overflow-hidden", editor: { className: "h-full [--editor-size:var(--size-code)]", height: "100%" } }
    : { body: "max-h-none", editor: { className: "[--editor-size:var(--size-code)]", maxHeight: "min(70vh, 640px)" } };

  return (
    <ViewerFrame
      still
      name={name}
      tools={<>{lead}<WrapButton {...wrapping} />{copy.button}</>}
      note={copy.refused}
      foot={<span>{plural(content.split("\n").length, "line")}</span>}
      bodyClass={room.body}
    >
      <CodeMirror
        value={content}
        extensions={extensions}
        theme="none"
        editable={false}
        basicSetup={{ lineNumbers: true, foldGutter: true, highlightActiveLine: false, searchKeymap: false, syntaxHighlighting: false }}
        {...room.editor}
      />
    </ViewerFrame>
  );
}
