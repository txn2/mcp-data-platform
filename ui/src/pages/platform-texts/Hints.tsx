import { useUnknownTools, type TextName, type UnknownTool } from "@/api/admin/hooks/texts";
import { Note } from "@/components/ui/say";
import { countWords } from "@/lib/documentMarkdown";
import { useDebounced } from "@/lib/useDebounced";
import { sayCount } from "@/lib/values";
import type { WritingState } from "./useWriting";
import { bytesOf, kilobytes, WORDS } from "./words";

const MOVE = "Move long rules to a Knowledge page and link to it with “Link”.";

function Length({ name, value, over, max }: { name: TextName; value: string; over: number; max: number }) {
  if (over > 0) return <Note tone="error" title={`Shorten the text by ${kilobytes(over)}.`}>The text has {kilobytes(bytesOf(value))}. The maximum is {kilobytes(max)}. {MOVE}</Note>;
  const words = countWords(value);
  if (words <= WORDS[name].longFrom) return null;
  return (
    <Note title={`This text is long: ${sayCount(words)} words.`}>
      {name === "description" ? "Two to five sentences are enough. Add rules under “Agent instructions”." : `Assistants load the full text in every conversation. Recommended: less than ${sayCount(WORDS[name].longFrom)} words. ${MOVE}`}
    </Note>
  );
}

const Tool = ({ children }: { children: string }) => <code className="font-mono text-code break-all">{children}</code>;

function Unknown({ tools }: { tools: UnknownTool[] }) {
  if (tools.length === 0) return null;
  return (
    <Note tone="warn" title={tools.length === 1 ? "This text contains a tool that does not exist" : "This text contains tools that do not exist"}>
      <ul className="grid gap-1">
        {tools.map(({ name, use }) => (
          <li key={name}>{use ? <><Tool>{name}</Tool> no longer exists. Use <Tool>{use}</Tool>.</> : <><Tool>{name}</Tool> is not a tool of this platform. Correct the name, or remove it.</>}</li>
        ))}
      </ul>
    </Note>
  );
}

/** What to look at before the text is saved, while it is written. */
export function Hints({ name, state: { text, value, dirty, over } }: { name: TextName; state: WritingState }) {
  const settled = useDebounced(value, 400);
  const checked = useUnknownTools(name, settled, dirty && over <= 0);
  return (
    <div className="grid gap-2 empty:hidden">
      <Length name={name} value={value} over={over} max={text.max_bytes ?? 0} />
      <Unknown tools={(dirty ? checked.data : text.unknown_tools) ?? []} />
    </div>
  );
}
