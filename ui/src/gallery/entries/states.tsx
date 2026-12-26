import { useState } from "react";
import { CalendarClock, Lock, Search, TriangleAlert, WifiOff } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded, Note, Result, Say } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { LONG_NAME, type GalleryEntry } from "../types";

function Retried() {
  const [tries, setTries] = useState(1);
  return <NotLoaded what="Your automations" still="They still run on time." tries={tries} onRetry={() => setTries(tries + 1)} details={"Dec 22, 2026, 4:10:07 PM\nLoading automations\n502 Bad Gateway\nRequest 7f3c2a91e04b"} />;
}

function Saved() {
  const [said, setSaid] = useState("");
  return <><Button onClick={() => setSaid("Saved")}>Save</Button><Result>{said}</Result></>;
}

export const states: GalleryEntry = {
  id: "page-states",
  title: "Empty, loading, error and result states",
  covers: ["say", "skeleton", "alert"],
  use: "When nothing else can be shown, in the middle of the page. When what is below is incomplete or old but useful, above it. For what someone just did, beside the button they pressed.",
  avoid: "An error never says only that something went wrong. An empty list is never shown when loading failed. Nothing is loaded again without asking after an error.",
  specimens: [
    { name: "Nothing yet", show: () => <Say icon={CalendarClock} title="No automations yet" actions={<><Button>New automation</Button><Button variant="outline">See an example</Button></>}>An automation runs a task for you, on a schedule or when something happens.</Say> },
    { name: "Nothing found", show: () => <Say icon={Search} title={`Nothing matches “${LONG_NAME}”`} actions={<Button variant="outline">Clear search</Button>}>Try fewer words, or part of a name.</Say> },
    { name: "Loading", show: () => <Loading className="w-full" /> },
    { name: "Could not be loaded", show: () => <Retried /> },
    { name: "Not for you", show: () => <Say icon={Lock} title="You do not have access to this page" actions={<><Button>Ask Priya Shah</Button><Button variant="outline">Back to Home</Button></>}>“Weekly sales by store” belongs to Priya Shah, and it was not shared with you.</Say> },
    { name: "Above content that is still useful", show: () => <><Say small icon={WifiOff} title="You are offline">Showing data from 4:02 PM. The page updates automatically when you are online again.</Say><Say small icon={TriangleAlert} title="Automations from “Store tools” are missing" actions={<Button variant="outline">Try again</Button>}>That application does not answer. The others below are complete.</Say></> },
    { name: "Where you pressed", show: () => <Saved /> },
    { name: "Notes", show: () => <div className="grid w-full max-w-md gap-3"><Note>Changes here reach everyone who can open the project.</Note><Note tone="warn" title="Copy the link now">Copy the link now. It will not be shown again.</Note><Note tone="error" title="The name was not saved">The connection dropped. Visitors still see “Store finder”.</Note></div> },
    { name: "On pages not yet redesigned", show: () => <div className="grid w-full max-w-md gap-3">{(["default", "warning", "destructive", "success"] as const).map((v) => <Alert key={v} variant={v}><TriangleAlert /><AlertTitle>Index is behind</AlertTitle><AlertDescription>12 pages wait to be read.</AlertDescription></Alert>)}<Skeleton className="h-6 w-40" /></div> },
  ],
};
