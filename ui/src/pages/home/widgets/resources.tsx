import { FileImage, FileSpreadsheet, FileText, Folder, type LucideIcon } from "lucide-react";

import type { ServerList } from "@/api/list";
import { useHomeList } from "@/api/portal/hooks/homeList";
import { useNames } from "@/api/portal/hooks/names";
import { FILES, type FileRow } from "@/api/portal/hooks/resourceList";
import { formatBytes } from "@/lib/format";
import { plural } from "@/lib/values";
import { libraryName } from "@/pages/resources/files/libraries";
import { placeHref } from "@/pages/resources/files/place";
import { useAuthStore } from "@/stores/auth";
import { Row, Rows } from "../Part";
import type { Settings, Widget } from "./contract";

const HOME = { base: "/resources" };
const ORDERS: Record<string, string> = { changed: "-changed", name: "name", size: "-size" };
const ICONS: Partial<Record<FileRow["group"], LucideIcon>> = { tables: FileSpreadsheet, pictures: FileImage };

/** In the order of time, what one person put into one folder within an hour is one row, so that it leaves the others in the list. */
function queryOf({ show, project, type, sort, n }: Settings): [string, string | number][] {
  const chosen: [string, string][] = [["library", show === "all" ? "" : String(show)], ["f.project", String(project)], ["f.group", String(type)]];
  return [sort === "changed" ? ["group", "uploads"] : ["only", "rows"], ...chosen.filter(([, value]) => value), ["sort", ORDERS[String(sort)]!], ["per_page", Number(n)]];
}

const libraryOf = (f: FileRow) => (f.library === "shared" ? "Shared with you" : libraryName(f.library, f.library_name));
const folderOf = (f: FileRow) => f.path?.split("/").pop() || libraryOf(f);

/** What a row is called, where it leads, and what is to know about it but who changed it. */
function rowOf(f: FileRow) {
  if (f.upload) return { icon: Folder, name: `${plural(f.upload.files, "file")} in ${folderOf(f)}`, to: placeHref({ library: f.library, path: f.path ?? "" }, HOME), about: [libraryOf(f)] };
  return { icon: ICONS[f.group] ?? FileText, name: f.name, to: `${HOME.base}/${encodeURIComponent(f.id)}`, about: [libraryOf(f), formatBytes(f.size_bytes)] };
}

/** The newest files in the libraries and projects of the reader (#3670). */
export const resources: Widget<ServerList<FileRow>> = {
  useRead: (settings, on) => useHomeList<FileRow>({ section: [...FILES, "list"], path: "/resources/list", query: queryOf(settings), on }),
  count: ({ items }) => items.length,
  link: { label: "All resources", to: placeHref({ library: "", path: "" }, HOME) },
  none: ({ show, project, type }) => (show !== "all" || project || type ? "No file matches these settings." : "No files yet. Upload one in Resources."),
  Show: ({ data: { items }, onNavigate }) => {
    const me = useAuthStore((s) => s.user?.email?.toLowerCase());
    const names = useNames(items.map((f) => f.changed_by));
    const who = (by: string) => (by.toLowerCase() === me ? "changed by you" : (names[by.toLowerCase()] ?? by));
    return (
      <Rows>
        {items.map((f) => {
          const { about, ...row } = rowOf(f);
          return <Row key={f.id} {...row} line={[...about, who(f.changed_by)].filter(Boolean).join(" · ")} at={f.updated_at} onNavigate={onNavigate} />;
        })}
      </Rows>
    );
  },
};
