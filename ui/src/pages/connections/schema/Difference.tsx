import type { SchemaDifference } from "@/api/admin/hooks/connectionSchema";
import { Note } from "@/components/ui/say";
import { sayCount } from "@/lib/values";
import { Few } from "../parts";
import { LISTS, sayInUse } from "./words";

const FEW = 10;

/** What another schema removes, changes and adds, and what uses it here. */
export function Difference({ d, todo }: { d: SchemaDifference; todo: string }) {
  const used = sayInUse(d);
  return (
    <>
      {used && <Note tone="warn" title={used.title}>{used.by} {todo}</Note>}
      {LISTS.map(({ id, title, help }) => {
        const ops = d[id] ?? [];
        const total = d.totals[id];
        return ops.length > 0 && (
          <section key={id} aria-label={title}>
            <h3 className="font-semibold">{title} <span className="font-normal text-muted-foreground">{sayCount(total)}</span></h3>
            {help && <p className="text-muted-foreground">{help}</p>}
            <Few items={ops} few={FEW} label={title} idOf={(o) => o.operation_id}>
              {(o) => (
                <li className="border-b py-1.5 last:border-b-0 wrap-anywhere">
                  <code className="font-mono text-code font-medium">{o.name || o.operation_id}</code>
                  {o.what?.map((what) => <span key={what} className="block text-muted-foreground">{what}</span>)}
                  {o.used_by?.length ? <span className="block text-warn">Used by {o.used_by.map((u) => u.name).join(", ")}</span> : null}
                </li>
              )}
            </Few>
            {total > ops.length && <p className="text-muted-foreground">The first {sayCount(ops.length)} of {sayCount(total)} are listed.</p>}
          </section>
        );
      })}
    </>
  );
}
