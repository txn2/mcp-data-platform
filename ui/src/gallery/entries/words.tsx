import { Word } from "@/components/ui/word";
import { GLOSSARY, type Term } from "@/lib/glossary";
import type { GalleryEntry } from "../types";

const TERMS = Object.entries(GLOSSARY) as [Term, string][];

export const words: GalleryEntry = {
  id: "words",
  title: "Words to know",
  covers: ["word"],
  use: "A word a person may not know, the first time it stands on a page. Pressing it opens its one sentence. The sentence is the same everywhere.",
  avoid: "Not on every mention, and not in a button or a heading. A page never writes its own sentence for a word in this list.",
  specimens: [
    { name: "In a sentence", show: () => <p>Give this <Word term="Persona">persona</Word> the <Word term="Connection">connection</Word> Warehouse, and allow the <Word term="Tool">tool</Word> that asks it questions.</p> },
    { name: "All notifications", show: () => <dl className="grid gap-2">{TERMS.map(([term, says]) => <div key={term}><dt className="font-semibold">{term}</dt><dd>{says}</dd></div>)}</dl> },
  ],
};
