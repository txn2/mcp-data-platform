import { lazy, Suspense } from "react";

import { Loading, NotLoaded } from "@/components/ui/say";
import { useText } from "./useText";

const SourceEditor = lazy(() => import("@/components/SourceEditor").then((m) => ({ default: m.SourceEditor })));

interface Props {
  textKey: readonly unknown[];
  url: string;
  name: string;
  contentType: string;
}

/** The text a document is written in, to read. */
export function Source({ textKey, url, name, contentType }: Props) {
  const read = useText(textKey, url);
  if (read.isError) return <div className="p-4"><NotLoaded what="The text" onRetry={() => void read.refetch()} /></div>;
  if (read.data === undefined) return <div className="px-4"><Loading label="Opening the text" /></div>;
  return <Suspense fallback={<div className="px-4"><Loading label="Opening the text" /></div>}><SourceEditor fill readOnly content={read.data} contentType={contentType} fileName={name} onChange={() => {}} /></Suspense>;
}
