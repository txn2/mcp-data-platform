import { useState } from "react";
import { Copy } from "lucide-react";

import type { PromptRow, PromptValue } from "@/api/prompts/types";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { TextField } from "@/components/ui/text-field";
import { copyText } from "@/lib/copyLink";
import { COPIED, sentenceOf } from "../parts/words";

const FEW = 4;

/** Fills in what the prompt needs and gives the sentence that runs it. The portal cannot run it: an assistant does. */
export function RunCard({ prompt }: { prompt: PromptRow }) {
  const [given, setGiven] = useState<Record<string, string>>({});
  const [all, setAll] = useState(false);
  const values = [...prompt.arguments].sort((a, b) => Number(b.required) - Number(a.required));
  const sentence = sentenceOf(prompt, given);
  const lacks = values.some((v) => v.required && !given[v.name]?.trim());
  return (
    <SectionCard title="Run it in a chat">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <p>{values.length > 0 ? "Fill in what the prompt needs, then copy the sentence into the chat with your AI assistant." : "Copy this sentence into the chat with your AI assistant."}</p>
        {values.length > 0 && (
          <div className="grid gap-3 md:grid-cols-2 lg:grid-cols-3">
            {(all ? values : values.slice(0, FEW)).map((v) => <Value key={v.name} value={v} given={given[v.name] ?? ""} onGive={(text) => setGiven({ ...given, [v.name]: text })} />)}
          </div>
        )}
        {values.length > FEW && <Button type="button" variant="link" className="justify-self-start px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${values.length} values`}</Button>}
        <div role="status" className="grid gap-1 rounded-md border bg-muted px-3 py-2.5">
          <p className="font-medium wrap-anywhere">{sentence}</p>
          {lacks && <p className="text-muted-foreground">Your assistant asks for what is still in &lt; &gt;.</p>}
        </div>
        <Button type="button" className="justify-self-start max-md:w-full" onClick={() => copyText(sentence, "The sentence", COPIED)}><Copy aria-hidden />Copy the sentence</Button>
      </div>
    </SectionCard>
  );
}

const Value = ({ value, given, onGive }: { value: PromptValue; given: string; onGive: (text: string) => void }) => (
  <TextField className="content-end" label={value.name} help={value.description || undefined} required={value.required} value={given} onChange={onGive} />
);
