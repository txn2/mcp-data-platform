import { Download, FileCode } from "lucide-react";

import { descriptionPath, useDescriptionText, type ApiDescription, type useDescription } from "@/api/admin/hooks/catalogDocuments";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { openHere } from "@/components/ui/list-name";
import { ListSheet } from "@/components/ui/list-sheet";
import { Loading, NotLoaded, Note } from "@/components/ui/say";
import { Fact, Facts, ItemLink, When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { inBase } from "@/lib/inApp";
import { apiCatalogPath, connectionPath } from "../address";
import type { Navigate } from "../CatalogTabs";
import { useSaving } from "../useSaving";
import { formatWord, languageOf, saySeen, withBreaks } from "./words";

const ASSISTANTS_READ = 1 << 20;

/** One description beside the list, with what stands in it. */
export function DescriptionSheet({ item, id, onNavigate, ...sheet }: ReturnType<typeof useDescription> & { id: string; onNavigate: Navigate }) {
  return (
    <ListSheet {...sheet} id={id} icon={FileCode} title={item?.filename ?? "API description"} what="This description">
      {item && (
        <>
          <Heed of={item} />
          <About of={item} onNavigate={onNavigate} />
          <Ways of={item} onNavigate={onNavigate} />
          <Content key={item.id} of={item} />
          {item.state === "read" && <p className="text-muted-foreground">{item.connection_kind === "api" ? "The file cannot be changed here. Change it in the API catalog of the connection. The next scan reads it again." : "The file cannot be changed here. The next scan reads the schema that the connection has then."}</p>}
        </>
      )}
    </ListSheet>
  );
}

function Heed({ of: { state, size_bytes: size } }: { of: ApiDescription }) {
  return (
    <>
      {state === "connection_deleted" && <Note><b>The connection of this file was deleted.</b> The file is the last one that a scan read. It does not change any more.</Note>}
      {state === "missing" && <Note><b>The last scan did not find this file any more.</b> It may have another name now, or the API catalog no longer has it. This is the last content that was read.</Note>}
      {size > ASSISTANTS_READ && <Note><b>Assistants can read only the first 1 MB of this file.</b> They may not know operations that come later.</Note>}
    </>
  );
}

function About({ of, onNavigate }: { of: ApiDescription; onNavigate: Navigate }) {
  const path = connectionPath(of.connection_kind, of.connection);
  return (
    <Facts>
      <Fact label="Connection">{of.state === "connection_deleted" ? <><bdi>{of.connection}</bdi>, deleted</> : <ItemLink name={of.connection} href={inBase(path)} onOpen={() => onNavigate(path)} />}</Fact>
      <Fact label="Format">{formatWord(of.format)}{of.made_from && `, made from ${of.made_from.toUpperCase()}`}</Fact>
      <Fact label="Size">{formatBytes(of.size_bytes)}</Fact>
      <Fact label={of.changes > 0 ? "Last change" : "Added"}><When at={of.updated_at} />{of.changes > 0 && "."}{saySeen(of)}</Fact>
    </Facts>
  );
}

function Ways({ of, onNavigate }: { of: ApiDescription; onNavigate: Navigate }) {
  const file = useSaving();
  const catalog = of.api_catalog && apiCatalogPath(of.api_catalog);
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button type="button" busy={file.saving && "Downloading…"} onClick={() => file.save(descriptionPath(of), of.filename)}><Download aria-hidden />Download</Button>
      {catalog && <Button asChild variant="outline"><a href={inBase(catalog)} onClick={openHere(() => onNavigate(catalog))}>Open the API catalog</a></Button>}
    </div>
  );
}

function Content({ of }: { of: ApiDescription }) {
  const { data: text, isError, refetch } = useDescriptionText(of);
  if (text === undefined) return isError ? <NotLoaded small what="The content" onRetry={() => void refetch()} /> : <Loading label="Loading the content" />;
  const broken = withBreaks(of, text);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <CodeBlock title="Content" text={broken ?? text} language={languageOf(of)} none="The file is empty." />
      {broken !== null && <p className="text-muted-foreground">Shown with line breaks. The download is the original.</p>}
    </div>
  );
}
