import * as React from "react";

import type { ChangeDetail } from "@/api/admin/hooks/changes";
import { Button } from "@/components/ui/button";

/** Names of tools. A pattern says that it is one. */
export function ToolList({ title, names }: { title?: string; names: string[] }) {
  if (names.length === 0) return null;
  return (
    <div className="grid gap-1">
      {title && <h4 className="font-semibold">{title}</h4>}
      <ul aria-label={title ?? "Tools"} className="grid gap-1 rounded-md border px-3 py-2.5">
        {names.map((name) => (
          <li key={name} className="wrap-anywhere">
            <code className="font-mono text-code">{name}</code>
            {name.includes("*") && <span className="text-muted-foreground"> all tools that match this name</span>}
          </li>
        ))}
      </ul>
    </div>
  );
}

const sayAll = (n: number) => (n === 1 ? "Show the other tool that was hidden" : `Show all ${n} hidden tools`);

/** Which tools a change hid and which it showed again. The whole list is one press away, where it is more than that. */
export function ToolNames({ tools: { hidden, shown, all } }: { tools: NonNullable<ChangeDetail["tools"]> }) {
  const [whole, setWhole] = React.useState(false);
  const same = hidden.length === 0 && shown.length === 0;
  return (
    <>
      {same && <p>Saved without changes.</p>}
      <ToolList title="Hidden with this change" names={hidden} />
      <ToolList title="Shown with this change" names={shown} />
      {whole && <ToolList title="All hidden tools after this change" names={all} />}
      {all.length > hidden.length && <div><Button type="button" variant="link" className="px-0" aria-expanded={whole} onClick={() => setWhole(!whole)}>{whole ? "Hide list" : sayAll(all.length)}</Button></div>}
    </>
  );
}
