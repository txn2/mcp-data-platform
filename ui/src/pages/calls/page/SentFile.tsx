import { FileText, Lock } from "lucide-react";

import type { FileSent } from "@/api/admin/types/calls";
import { useAsset } from "@/api/portal/hooks";
import { useResource } from "@/api/resources/hooks";
import { ItemLink } from "@/components/ui/values";
import { entityHref, parseRef } from "@/lib/entityRefs";
import { formatBytes } from "@/lib/format";
import { inBase } from "@/lib/inApp";

/** What the file is called, for a reader who may open it. */
function useFile({ reference }: FileSent) {
  const { type, id } = parseRef(reference) ?? { type: "unknown", id: "" };
  const resource = useResource(type === "resource" ? id : "").data;
  const asset = useAsset(type === "asset" ? id : "").data;
  const name = resource ? resource.original_filename || resource.filename : asset?.name;
  return { type, name, path: name && entityHref(type, id) };
}

export function SentFile({ file, onNavigate }: { file: FileSent; onNavigate: (path: string) => void }) {
  const { type, name, path } = useFile(file);
  const Icon = path ? FileText : Lock;
  const about = [file.part ? `Sent as “${file.part}”` : "Full request body", type === "asset" ? "Asset" : "Resource", `Version ${file.version}`, formatBytes(file.size_bytes)];
  return (
    <li className="flex items-start gap-2.5 border-b py-2 last:border-b-0">
      <Icon aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      <span className="grid min-w-0 justify-items-start">
        {name && path ? <ItemLink name={name} href={inBase(path)} onOpen={() => onNavigate(path)} /> : <span className="text-muted-foreground">A file you do not have access to</span>}
        <span className="text-xs text-muted-foreground">{about.join(" · ")}</span>
      </span>
    </li>
  );
}
