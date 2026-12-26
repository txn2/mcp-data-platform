import { useState } from "react";
import { Download } from "lucide-react";

import type { SchemaDocument } from "@/api/portal/catalog";
import { useSchemaText } from "@/api/portal/hooks/catalogTables";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { Loading, NotLoaded } from "@/components/ui/say";
import { saveBlob } from "@/lib/download";
import { formatBytes } from "@/lib/format";
import { sayDateAndHour } from "@/lib/values";
import { placeOf } from "../parts/catalogPlaces";
import { Part } from "../parts/ThingPage";

/** What an operation takes and answers, as its service describes it. It is read only when it is asked for. */
export function SchemaCard({ reference }: { reference: string }) {
  const [open, setOpen] = useState(false);
  const { data, isError, refetch } = useSchemaText(reference, open);
  const name = data?.filename ?? placeOf(reference).path;
  return (
    <Part title={<span className="flex flex-wrap items-center justify-between gap-2">Request and response<Button type="button" variant="outline" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide it" : "Show it"}</Button></span>}>
      <p className="text-muted-foreground wrap-anywhere">{name}{data && `, ${formatBytes(data.size_bytes)}, version ${data.version}, from ${sayDateAndHour(new Date(data.updated_at))}`}</p>
      {open && <Text document={data} failed={isError} onAgain={() => void refetch()} />}
    </Part>
  );
}

function Text({ document, failed, onAgain }: { document?: SchemaDocument; failed: boolean; onAgain: () => void }) {
  if (!document) return failed ? <NotLoaded small what="The text" onRetry={onAgain} /> : <Loading label="Loading the text" />;
  const { filename, content, mime_type: type } = document;
  return (
    <>
      <CodeBlock title={`The text of ${filename}`} text={content} />
      <div><Button type="button" variant="outline" onClick={() => saveBlob(new Blob([content], { type }), filename)}><Download aria-hidden />Download it</Button></div>
    </>
  );
}
