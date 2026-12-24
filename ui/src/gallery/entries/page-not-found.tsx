import { useState } from "react";
import { BookOpen, LayoutGrid, Zap } from "lucide-react";
import { InsideAPage } from "@/pages/gate/Frame";
import { NotHere, type NotHereProps, type Place } from "@/pages/gate/NotHere";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const ASSETS: Place = { path: "/assets", name: "Assets", icon: LayoutGrid };
const FOUND: Place[] = [
  { path: "/assets/1", name: "Weekly sales by store", kind: "Asset", icon: LayoutGrid },
  { path: "/automations/2", name: "Weekly sales, every Monday", kind: "Automation", icon: Zap },
  { path: "/knowledge/pages/3", name: "What counts as a sale", kind: "Knowledge page", icon: BookOpen },
];

function Page({ query: first = "", found = [], ...props }: Partial<NotHereProps>) {
  const [query, setQuery] = useState(first);
  return (
    <InsideAPage.Provider value={true}>
      <NotHere
        address="/portal/asets/weekly-sales"
        search="ready"
        onSearchAgain={() => {}}
        onOpen={() => {}}
        allResults={`/search?q=${encodeURIComponent(query)}`}
        {...props}
        query={query}
        onQuery={setQuery}
        found={found}
      />
    </InsideAPage.Provider>
  );
}

export const pageNotFound: GalleryEntry = {
  id: "page-not-found",
  title: "Page not found",
  covers: [],
  use: "For an address with nothing behind it. It shows the address, names the section it nearly spells, and searches for the words in it.",
  avoid: "Do not show an empty section, which reads as if the person had nothing there. Do not send them somewhere else without saying so.",
  specimens: [
    { name: "A section nearly spelled", show: () => <Page near={[ASSETS]} query="weekly sales" found={FOUND} /> },
    { name: "Nothing in the address", show: () => <Page address="/portal/nonesuch" /> },
    { name: "Nothing found", show: () => <Page query="weekly sails" /> },
    { name: "Searching", show: () => <Page query="weekly sales" search="busy" /> },
    { name: "The search failed", show: () => <Page query="weekly sales" search="failed" /> },
    { name: "A thing that is not there", show: () => <Page address="/portal/assets/9f31c2aa-weekly-sales" thing={{ noun: "asset", section: ASSETS, trash: "/trash" }} query="weekly sales" found={FOUND.slice(0, 1)} /> },
    { name: "The longest", show: () => <Page address={`/portal/${LONG_WORD.repeat(8)}`} near={[ASSETS]} query={LONG_NAME.slice(0, 80)} found={[{ ...FOUND[0]!, name: LONG_NAME }, { ...FOUND[1]!, name: LONG_WORD }]} /> },
  ],
};
