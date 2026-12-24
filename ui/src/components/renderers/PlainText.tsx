import { useState } from "react";
import { WrapButton } from "@/components/ui/code";
import { useCopyText } from "@/components/ui/document-parts";
import { ViewerEmpty, ViewerFrame } from "@/components/ui/viewer";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";

/** Text with nothing to lay out. Its lines wrap until the reader says otherwise. */
export function PlainText({ text, fileName }: { text: string; fileName?: string }) {
  const name = fileName || "Text";
  const [wrap, setWrap] = useState(true);
  const copy = useCopyText(text, name);
  if (text === "") return <ViewerFrame name={name}><ViewerEmpty /></ViewerFrame>;
  return (
    <ViewerFrame
      name={name}
      tools={<><WrapButton wrap={wrap} toggle={() => setWrap(!wrap)} />{copy.button}</>}
      note={copy.refused}
      foot={<span>{plural(text.split("\n").length, "line")}</span>}
    >
      <pre className={cn("p-4 font-mono text-code", wrap && "whitespace-pre-wrap wrap-anywhere")}>{text}</pre>
    </ViewerFrame>
  );
}
