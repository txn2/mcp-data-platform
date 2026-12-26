import type { FlowGraph } from "@/api/automations/flow";
import { Button } from "@/components/ui/button";
import { CopyLine } from "@/components/ui/code";
import { DocumentCard } from "@/components/ui/document-parts";
import { plural, sayCount } from "@/lib/values";
import { Few } from "../parts/Few";

const FIRST = 20;

/** What a library offers in place of steps, and how an automation gets it. */
export function FunctionsToLoad({ library: { functions, load }, onLine }: { library: NonNullable<FlowGraph["library"]>; onLine: (line: number) => void }) {
  if (functions.length === 0) return <DocumentCard title="No functions to load"><p>This library has no function that an automation can use. Functions whose names begin with _ can be used only inside the library.</p></DocumentCard>;
  return (
    <DocumentCard title={`${plural(functions.length, "function")} to load`}>
      <p className="text-muted-foreground">A library has no steps of its own. Automations load these functions and use them.</p>
      <Few items={functions} most={FIRST}>
        {(shown) => (
          <ul>
            {shown.map((f) => (
              <li key={f.name} className="grid gap-0.5 border-t py-2 first:border-t-0">
                <code className="font-mono text-code wrap-anywhere"><b>{f.name}</b>({f.params})</code>
                <span className={f.doc ? undefined : "text-muted-foreground"}>{f.doc || "No description"}</span>
                <div><Button type="button" variant="link" className="px-0" onClick={() => onLine(f.line)}>Line {sayCount(f.line)}</Button></div>
              </li>
            ))}
          </ul>
        )}
      </Few>
      {load && <CopyLine title={`Load ${functions.length === 1 ? "it" : "them"} with this line`} text={load} />}
    </DocumentCard>
  );
}
