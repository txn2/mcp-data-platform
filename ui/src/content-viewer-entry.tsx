import { createRoot } from "react-dom/client";

import { SharedAsset } from "./viewer/SharedAsset";
import { SharedCollection } from "./viewer/SharedCollection";
import { SharedContent } from "./viewer/SharedContent";
import { useLook } from "./viewer/SharedHeader";
import type { SharedPage } from "./viewer/shared";

// What a shared link opens. The server drew the header, the footer and a plain
// page that works without this script (internal/portal/shareview/page.html);
// this draws the content in its place from the data beside it.

/** The content alone, for a frame around it. */
function Embedded({ page }: { page: SharedPage }) {
  useLook();
  return <SharedContent file={page.file!} name={page.name} />;
}

function Shared({ page }: { page: SharedPage }) {
  if (page.embedded && page.file) return <Embedded page={page} />;
  return page.collection ? <SharedCollection page={page} /> : <SharedAsset page={page} />;
}

const data = document.getElementById("shared-data");
const root = document.getElementById("shared-page");
if (data && root) createRoot(root).render(<Shared page={JSON.parse(data.textContent!) as SharedPage} />);
