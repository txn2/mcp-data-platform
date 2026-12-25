import { Copy } from "lucide-react";

import type { Found } from "@/api/portal/hooks/knowledgeSearch";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { Fact, Facts } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { KIND } from "./kinds";

const EXAMPLE: Partial<Record<Found["kind"], (f: Found) => string>> = {
  operation: (f) => `Use “${f.name}”${f.place ? ` in ${f.place}` : ""} for me, and ask me for what it needs.`,
  connection: (f) => `What can I look up in ${f.name}?`,
};
const say = (f: Found) => (EXAMPLE[f.kind] ?? (() => `Tell me about “${f.name}”.`))(f);

const about = (f: Found) => (f.kind === "operation" && f.place ? `An operation of ${f.place}` : f.kind === "connection" ? "A connected system" : KIND[f.kind].one);

/** What has no page for this reader still says what it is, and how to use it. */
export function NoPage({ found, onClose }: { found: Found | null; onClose: () => void }) {
  if (!found) return null;
  const example = say(found);
  return (
    <Sheet
      open
      onClose={onClose}
      title={found.name}
      about={about(found)}
      startAt="title"
      footer={<><Button type="button" onClick={onClose}>Close</Button><Button type="button" variant="outline" onClick={() => copyText(example, "The example")}><Copy aria-hidden />Copy the example</Button></>}
    >
      {found.text && <p className="mb-3 wrap-anywhere">{found.text}</p>}
      <Facts>
        <Fact label="Who can use it">You can, through your persona</Fact>
        <Fact label="How">Ask your assistant. For example: “{example}”</Fact>
      </Facts>
    </Sheet>
  );
}
