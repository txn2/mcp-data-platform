import { useMemo, useRef, useState } from "react";
import { File as FileIcon } from "lucide-react";

import { apiFetch } from "@/api/portal/client";
import type { FileRow } from "@/api/portal/hooks/resourceList";
import { Button } from "@/components/ui/button";
import { PickManyField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem, PickSource } from "@/lib/picker";
import { sayKind } from "./Files";
import type { Ready } from "./attachments";

type Row = Pick<FileRow, "id" | "filename" | "name" | "path" | "size_bytes">;

/** Chooses files the project already has. They are attached as they are, without a copy. */
export function FromResources({ project, onChoose, onClose }: { project: string; onChoose: (files: Ready[]) => void; onClose: () => void }) {
  const [ids, setIds] = useState<string[]>([]);
  const seen = useRef(new Map<string, Row>());
  const source = useMemo((): PickSource => ({
    word: ["file", "files"],
    placeholder: "Search the project’s files",
    search: async (q, signal) => {
      const asked = new URLSearchParams({ library: `project:${project}`, per_page: "30", ...(q ? { q } : { sort: "-changed" }) });
      const { items, total } = await apiFetch<{ items: Row[]; total: number }>(`/resources/list?${asked}`, { signal });
      for (const f of items) seen.current.set(f.id, f);
      return { items: items.map((f): PickItem => ({ id: f.id, name: f.name || f.filename, detail: [sayKind(f.filename, f.size_bytes), f.path && `in ${f.path}`].filter(Boolean).join(", "), icon: FileIcon })), total };
    },
  }), [project]);
  const choose = () => {
    const files = ids.flatMap((id) => seen.current.get(id) ?? []);
    onChoose(files.map((f) => ({ id: f.id, name: f.filename, size: f.size_bytes, library: true, at: Date.now() })));
    onClose();
  };
  return (
    <Sheet
      open
      kind="small"
      title="Attach from Resources"
      dirty={false}
      onClose={onClose}
      onSubmit={() => ids.length > 0 && choose()}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" disabled={ids.length === 0}>Attach</Button></>}
    >
      <PickManyField label="Files" help="A file the project already has. It is not copied." source={source} value={ids} onChange={setIds} />
    </Sheet>
  );
}
