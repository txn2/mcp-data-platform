import { http, HttpResponse } from "msw";

import { search } from "./about";

// The folders of Resources a site can show.

const PORTAL = "/api/v1/portal";
const LIBRARIES = [{ library: "mine" }, { library: "global" }, { library: "project:prj_acme", name: "ACME website relaunch" }, { library: "shared" }];
const FOLDERS = [
  ["global", "photos of stores", 240], ["global", "newsroom", 31], ["global", "newsroom drafts", 9], ["global", "brand and signs", 18], ["global", "documentation/opening hours", 4],
  ["mine", "website texts", 12], ["project:prj_acme", "approved news", 14], ["project:prj_acme", "website export", 63],
] as const;
const viewOf = ([library, path, files]: (typeof FOLDERS)[number]) => ({ library, library_name: LIBRARIES.find((l) => l.library === library)?.name, path, name: path.split("/").pop(), files, size_bytes: files * 48_000, may_change: true });

export const siteResourceHandlers = [
  http.get(`${PORTAL}/resources/libraries`, () => HttpResponse.json({ items: LIBRARIES })),
  http.get(`${PORTAL}/resources/folders`, ({ request }) => {
    const words = (search(request).get("q") ?? "").toLowerCase();
    const library = search(request).get("library");
    const found = FOLDERS.filter(([l, path]) => (library ? l === library : true) && path.toLowerCase().includes(words));
    return HttpResponse.json({ folder: null, items: found.map(viewOf), total: found.length });
  }),
];
