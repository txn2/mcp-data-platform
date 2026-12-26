import * as React from "react";
import { Copy } from "lucide-react";

import type { OperationDetail } from "@/api/apis/operations";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { useCopy } from "@/lib/useCopy";
import { Part } from "./Part";
import { hasGaps } from "./request";
import type { Given, OperationUse } from "./use";

const kept = (key: string) => localStorage.getItem(key) ?? "";

/** The request, ready to copy, in the form the reader needs. */
export function RequestCard({ op, given, use, onNavigate }: { op: OperationDetail; given?: Given; use: OperationUse; onNavigate: (path: string) => void }) {
  const [chosen, setChosen] = React.useState(() => kept(use.remembers));
  const forms = use.forms(op, given);
  const form = forms.find((f) => f.id === chosen) ?? forms[0]!;
  const { copied, copy } = useCopy();
  const text = React.useRef<HTMLPreElement>(null);
  const choose = (id: string) => {
    localStorage.setItem(use.remembers, id);
    setChosen(id);
  };
  React.useEffect(() => {
    if (copied !== "no" || !text.current) return;
    toast({ text: "Copying failed. The text is selected so that you can copy it yourself." });
    window.getSelection()?.selectAllChildren(text.current);
  }, [copied]);
  return (
    <Part title="Request">
      {forms.length > 1 && <SegmentedControl label="Request format" className="w-full" value={form.id} onChange={choose} options={forms.map((f) => ({ value: f.id, label: f.label, text: f.label }))} />}
      <pre ref={text} tabIndex={0} aria-label="Request" className="max-h-96 min-w-0 overflow-auto rounded-md border bg-muted p-3 font-mono text-code whitespace-pre-wrap wrap-anywhere outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring md:whitespace-pre">{form.text}</pre>
      <p className="text-muted-foreground">{hasGaps(form.text) && "Replace the placeholders in < >. "}{form.note}</p>
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" done={copied === "yes" && "Copied"} onClick={() => copy(form.text)}><Copy aria-hidden />Copy</Button>
        {/MCP_API_KEY/.test(form.text) && <Button asChild variant="link"><a href={inBase("/settings#keys")} onClick={openHere(() => onNavigate("/settings#keys"))}>API keys</a></Button>}
      </div>
    </Part>
  );
}
