import * as React from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { countCharacters } from "@/lib/documentMarkdown";
import type { LinkTarget } from "@/lib/useLinkSearch";
import { plural } from "@/lib/values";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

// Loaded when it is drawn: the editor needs a browser, and Playwright reads
// this file outside one.
const MarkdownEditor = React.lazy(() => import("@/components/MarkdownEditor").then((m) => ({ default: m.MarkdownEditor })));

const TEXT = `# Weekly sales by store

Use this for the **Monday call**. It covers the last full week, Monday to Sunday.

- Closed stores are listed at the end
- Returns are taken off the total
- See [How we count a sale](https://example.com/sale) for the rules

| Region | Sales | Returns |
| --- | --- | --- |
| North | 412,300 | 9,120 |
| South | 388,150 | 11,480 |

> Ask the sales team before changing the totals.`;
const TASKS = `Before we open:

- [x] Print the menus
- [ ] Call the printer again
- [ ] Put up the sign`;
const LONGEST = `# ${LONG_NAME}

| Store | District | Manager | Sales this week | Sales last week | Sales last year | Returns | Exchanges |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 101 Springfield | Northern and coastal | ${LONG_NAME} | 41,200 | 40,100 | 39,800 | 912 | 140 |

\`\`\`
SELECT store_id, district, manager, sum(net_sales) AS sales, sum(returns) AS returns, sum(exchanges) AS exchanges FROM sales.weekly.store_totals GROUP BY 1, 2, 3
\`\`\`

https://reports.example.com/${LONG_WORD.repeat(3)}`;
const MANY = Array.from({ length: 70 }, (_, i) => `## Part ${i + 1}\n\n${"Every store is listed with its sales, returns and exchanges for the week. ".repeat(8).trim()}`).join("\n\n");
const near = (n: number) => "Each store is listed with its sales. ".repeat(400).slice(0, n);

const recent: LinkTarget[] = [
  { kind: "asset", id: "a1", name: "Weekly sales by store" },
  { kind: "asset", id: "a2", name: "Returns by region" },
  { kind: "knowledge_page", id: "k1", name: "How we count a sale" },
  { kind: "prompt", id: "p1", name: "Write the Monday summary" },
  { kind: "resource", id: "r1", name: "returns-policy.pdf" },
];
const PIXEL = "data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7";

interface PlaceProps {
  title: string;
  about: string;
  start: string;
  max?: number;
  written?: string;
  fails?: boolean;
  high?: string;
}

function Place({ title, about, start, max, written = start, fails = false, high = "380px" }: PlaceProps) {
  const [client] = React.useState(() => new QueryClient());
  const [text, setText] = React.useState(written);
  const [saved, setSaved] = React.useState(start);
  const [busy, setBusy] = React.useState(false);
  const [failed, setFailed] = React.useState(fails);
  const over = max === undefined ? 0 : countCharacters(text) - max;
  const same = text === saved;
  const save = () => {
    if (same || busy || over > 0) return;
    setBusy(true);
    setFailed(false);
    setTimeout(() => { setBusy(false); setSaved(text); }, 600);
  };
  return (
    <QueryClientProvider client={client}>
      <div className="grid w-full min-w-0 gap-2.5">
        {failed && <Note tone="error" title="The file could not be saved, because the connection was lost Your text is kept."><Button type="button" variant="outline" className="mt-2" onClick={save}>Try again</Button></Note>}
        <div><div className="font-semibold">{title}</div><div className="text-muted-foreground">{about}</div></div>
        <MarkdownEditor label={title} value={text} onChange={setText} minHeight={high} max={max} saved={saved} busy={busy} onSave={save} recent={recent} onPicture={() => Promise.resolve({ name: "Store map", address: PIXEL })} />
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" busy={busy && "Saving…"} disabled={same || over > 0} onClick={save}>Save</Button>
          <Button type="button" variant="outline" disabled={same || busy} onClick={() => setText(saved)}>Discard changes</Button>
          {over > 0 && <span className="text-destructive">Remove {plural(over, "character")} to save.</span>}
        </div>
      </div>
    </QueryClientProvider>
  );
}

function Prompt() {
  const [text, setText] = React.useState("Compare the sales of {{store}} in {{month}} with the month before.");
  return <MarkdownEditor label="Prompt text" value={text} onChange={setText} minHeight="120px" values={["store", "month"]} />;
}

const PAGE = { title: "Knowledge page", about: "People and assistants see this page when they search for the topic." };
const COLLECTION = { title: "Collection description", about: "Shown at the top of the collection.", max: 1000 };

export const markdownEditor: GalleryEntry = {
  id: "markdown-editor",
  title: "Markdown editor",
  covers: ["document-link", "markdown-tools", "task-box"],
  use: "Where people write a few paragraphs for colleagues or assistants. Plain typing is enough, and the buttons write the marks. It opens on Write; Side by side and Preview are choices.",
  avoid: "Not for a line or two, which have a text box, or for code, which has the code editor.",
  specimens: [
    { name: "A page", show: () => <Place {...PAGE} start={TEXT} /> },
    { name: "Empty", show: () => <Place title="Section description" about="Shown above the items in this section." start="" high="120px" /> },
    { name: "Near the limit", show: () => <Place {...COLLECTION} start="" written={near(880)} high="160px" /> },
    { name: "Over the limit", show: () => <Place {...COLLECTION} start="" written={near(1144)} high="160px" /> },
    { name: "A task list", show: () => <Place title="Comment" about="Colleagues check the boxes once it is posted." start={TASKS} high="120px" /> },
    { name: "Could not save", show: () => <Place {...PAGE} start={TEXT} written={`${TEXT}\n\nAdded today.`} fails high="160px" /> },
    { name: "The longest", show: () => <Place {...PAGE} start={LONGEST} /> },
    { name: "Many", show: () => <Place {...PAGE} start={MANY} /> },
    { name: "With the values of a prompt", show: () => <Prompt /> },
    { name: "To read only", show: () => <MarkdownEditor label="Description" value={TEXT.replace("# ", "### ")} onChange={() => {}} readOnly /> },
    { name: "To read only, empty", show: () => <MarkdownEditor label="Description" value="" onChange={() => {}} readOnly /> },
  ],
};
