import type { Refusal } from "@/api/automations/code";
import { Button } from "@/components/ui/button";
import { sayCount } from "@/lib/values";
import { Few } from "../parts/Few";

type Item = NonNullable<Refusal["items"]>[number];

const FIRST = 8;

export const sayLine = (from: number, to = from) => (from === to ? `Line ${sayCount(from)}` : `Lines ${sayCount(from)} to ${sayCount(to)}`);

function Mistake({ item: { line, to_line, text, hint, name }, onLine }: { item: Item; onLine?: (from: number, to?: number) => void }) {
  const place = line ? sayLine(line, to_line) : "";
  return (
    <li className="border-t py-2 first:border-t-0 wrap-anywhere">
      {place && (onLine ? <Button type="button" variant="link" className="px-0 max-md:min-h-11" onClick={() => onLine(line!, to_line)}>{place}</Button> : <span className="font-semibold">{place}</span>)}
      {name && <p><code className="font-mono text-code">{name}</code></p>}
      {text && <p>{text}</p>}
      {hint && <p className="text-muted-foreground">{hint}</p>}
    </li>
  );
}

/** Each reason why code is not saved, with the lines it is about. The title of the first stands in the heading around it. */
export function Refusals({ refusals, onLine }: { refusals: Refusal[]; onLine?: (from: number, to?: number) => void }) {
  return refusals.map((r, i) => (
    <div key={r.why + String(i)} className="grid gap-1">
      {i > 0 && <h4 className="font-semibold">{r.title}</h4>}
      {r.text && <p className="whitespace-pre-wrap wrap-anywhere">{r.text}</p>}
      {r.items && r.items.length > 0 && <Few items={r.items} most={FIRST}>{(shown) => <ul>{shown.map((item, n) => <Mistake key={`${n}:${item.line}`} item={item} onLine={onLine} />)}</ul>}</Few>}
    </div>
  ));
}
