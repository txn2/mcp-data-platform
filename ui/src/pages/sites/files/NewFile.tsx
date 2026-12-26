import { useState } from "react";

import { DEV } from "@/api/sites/site";
import { useFileFolder } from "@/api/sites/files";
import { SegmentField } from "@/components/ui/choice-field";
import { TextField } from "@/components/ui/text-field";
import { endingOf } from "@/lib/file";
import { FormSheet } from "../FormSheet";
import { bareAddress, quoted, toFile } from "../words";
import type { FileDialogProps } from "./FileDialogs";
import { addressPath, nameProblem } from "./kinds";
import { SiteFolderField } from "./SiteFolderField";

const ENDINGS = { page: "html", css: "css", js: "js", data: "json", text: "txt" };
type Kind = keyof typeof ENDINGS;

/** "news/summer-sale.html" for the page "summer sale" in "news/". */
export function pathFor(kind: Kind, folder: string, name: string): string {
  const typed = name.trim().replace(/^\/+/, "").replace(/\s+/g, "-");
  if (!typed) return "";
  return `${folder}${typed}${endingOf(typed) || typed.startsWith("_") ? "" : `.${ENDINGS[kind]}`}`;
}

/** What a new file is called. Its text is written next, and nothing is stored before that is saved. */
export function NewFile({ site, asked, onClose, onNavigate }: FileDialogProps) {
  const [kind, setKind] = useState<Kind>("page");
  const [folder, setFolder] = useState<string | null>(asked.path);
  const [name, setName] = useState("");
  const path = pathFor(kind, folder ?? "", name);
  const there = useFileFolder(site.name, folder ?? "", "name", 1, folder !== null).data?.items ?? [];
  const check = () => nameProblem(path) || (there.some((f) => f.path === path) ? `A file named ${quoted(path)} already exists. Choose another name.` : "");
  const address = site.addresses[DEV] ? `${bareAddress(site.addresses[DEV])}${addressPath(path)}` : "";
  return (
    <FormSheet title="New file" act="Continue" acting="Continue" fault="" dirty={name !== ""} busy={false} onSubmit={() => { onClose(); onNavigate(toFile(site.name, path, true)); }} onClose={onClose}>
      <SegmentField label="Type" value={kind} onChange={setKind} options={[{ value: "page", label: "Page" }, { value: "css", label: "Stylesheet" }, { value: "js", label: "Script" }, { value: "data", label: "Data" }, { value: "text", label: "Text" }]} />
      <SiteFolderField site={site.name} value={folder} onChange={setFolder} />
      <TextField label="Name" required max={200} example="summer-sale" missing="Enter a name, such as summer-sale." value={name} onChange={setName} check={check} />
      {path && <p className="text-muted-foreground wrap-anywhere">{kind === "page" && address ? `Address in dev: ${address}` : `File: ${path}`}</p>}
      <p className="text-muted-foreground">The file is saved after you add its content.</p>
    </FormSheet>
  );
}
