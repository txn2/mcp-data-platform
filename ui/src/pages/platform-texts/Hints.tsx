import { useUnknownTools, type TextName, type UnknownTool } from "@/api/admin/hooks/texts";
import { Note } from "@/components/ui/say";
import { countWords } from "@/lib/documentMarkdown";
import { useDebounced } from "@/lib/useDebounced";
import { sayCount } from "@/lib/values";
import type { WritingState } from "./useWriting";
import { bytesOf, kilobytes, WORDS } from "./words";

const MOVE = "Put long rules on a Knowledge page and link to it here with “Link”.";

function Length({ name, value, over, max }: { name: TextName; value: string; over: number; max: number }) {
  if (over > 0) return <Note tone="error" title={`Take out ${kilobytes(over)}.`}>This is {kilobytes(bytesOf(value))}, and {kilobytes(max)} is the most. {MOVE}</Note>;
  const words = countWords(value);
  if (words <= WORDS[name].longFrom) return null;
  return (
    <Note title={`This is long: ${sayCount(words)} words.`}>
      {name === "description" ? "Two to five sentences are enough here. Rules belong in “Agent instructions”." : `Every assistant reads all of it in every conversation. Under ${sayCount(WORDS[name].longFrom)} words is best. ${MOVE}`}
    </Note>
  );
}

const Tool = ({ children }: { children: string }) => <code className="font-mono text-code break-all">{children}</code>;

function Unknown({ tools }: { tools: UnknownTool[] }) {
  if (tools.length === 0) return null;
  return (
    <Note tone="warn" title={tools.length === 1 ? "A tool in this text does not exist" : "Some tools in this text do not exist"}>
      <ul className="grid gap-1">
        {tools.map(({ name, use }) => (
          <li key={name}>{use ? <><Tool>{name}</Tool> does not exist any more. Use <Tool>{use}</Tool>.</> : <><Tool>{name}</Tool> is not a tool of this platform. Correct the name, or take it out.</>}</li>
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
