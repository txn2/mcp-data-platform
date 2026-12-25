import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { toastWithUndo } from "@/api/changes";
import { updateFile } from "@/api/portal/hooks/fileActions";
import { againFiles } from "@/api/portal/hooks/resourceList";
import type { Resource } from "@/api/resources/types";
import { ListField } from "@/components/ui/choice-field";
import { TextField } from "@/components/ui/text-field";
import { endingOf } from "@/lib/file";
import { useSending } from "@/lib/useSending";
import { FormSheet } from "../files/FileForms";

/** The kinds people choose, each with the endings of the files that have it. */
const KINDS: { type: string; name: string; endings: string[] }[] = [
  { type: "text/csv", name: "Table (CSV)", endings: ["csv"] },
  { type: "text/tab-separated-values", name: "Table (TSV)", endings: ["tsv"] },
  { type: "text/markdown", name: "Text page (Markdown)", endings: ["md", "markdown"] },
  { type: "text/plain", name: "Plain text", endings: ["txt", "log"] },
  { type: "application/pdf", name: "PDF", endings: ["pdf"] },
  { type: "image/png", name: "Picture (PNG)", endings: ["png"] },
  { type: "image/jpeg", name: "Picture (JPEG)", endings: ["jpg", "jpeg"] },
  { type: "image/gif", name: "Picture (GIF)", endings: ["gif"] },
  { type: "image/webp", name: "Picture (WebP)", endings: ["webp"] },
  { type: "image/svg+xml", name: "Drawing (SVG)", endings: ["svg"] },
  { type: "text/html", name: "Web page", endings: ["html", "htm"] },
  { type: "application/json", name: "JSON", endings: ["json"] },
  { type: "application/xml", name: "XML", endings: ["xml"] },
  { type: "application/yaml", name: "YAML", endings: ["yaml", "yml"] },
  { type: "application/zip", name: "ZIP archive", endings: ["zip"] },
];
const OTHER = "other";
const MEDIA_TYPE = /^[a-z]+\/[a-z0-9][a-z0-9.+-]*$/i;

/** The kind that the file's name says comes first, for that is the one it mostly should have. */
export function kindsFor(filename: string) {
  const ending = endingOf(filename);
  const fits = KINDS.filter((k) => k.endings.includes(ending));
  return { fits: fits[0]?.type, all: [...fits, ...KINDS.filter((k) => !fits.includes(k))] };
}

/** Says what a file is, where it was taken for something else. Its content stays as it is. */
export function KindSheet({ file, onClose }: { file: Resource; onClose: () => void }) {
  const qc = useQueryClient();
  const { fits, all } = kindsFor(file.filename);
  const known = all.some((k) => k.type === file.mime_type);
  const [chosen, setChosen] = useState(known ? file.mime_type : OTHER);
  const [typed, setTyped] = useState(known ? "" : file.mime_type);
  const state = useSending("The kind was not changed");
  const type = chosen === OTHER ? typed.trim() : chosen;
  const done = () => {
    againFiles(qc);
    toastWithUndo("The kind is changed", () => updateFile(file.id, { content_type: file.mime_type }), () => againFiles(qc));
    onClose();
  };
  return (
    <FormSheet title="Change the file kind" about={<>“{file.display_name}”</>} act="Save" doing="Saving…" state={state} dirty={type !== file.mime_type} reason={type === file.mime_type ? "It is this kind now." : undefined} onClose={onClose} onSubmit={() => state.run(() => updateFile(file.id, { content_type: type }), { onDone: done })}>
      <ListField
        label="Kind"
        required
        help="The kind controls how the file is displayed and searched. The file is not changed."
        value={chosen}
        onChange={setChosen}
        options={[...all.map((k) => ({ value: k.type, label: k.name, help: k.type === fits ? `${k.type}, as its name says` : k.type })), { value: OTHER, label: "Another kind", help: "By its media type" }]}
      />
      {chosen === OTHER && <TextField label="Media type" required example="application/geo+json" value={typed} onChange={setTyped} check={(v) => (MEDIA_TYPE.test(v.trim()) ? "" : "Write it with a slash, such as application/geo+json.")} />}
    </FormSheet>
  );
}
