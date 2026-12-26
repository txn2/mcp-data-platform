import { useQuery } from "@tanstack/react-query";

import { nameAvailable, useNameAvailable } from "@/api/admin/hooks/connectionEditor";
import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { Button } from "@/components/ui/button";
import { TextField } from "@/components/ui/text-field";
import { useDebounced } from "@/lib/useDebounced";
import { nameFrom, tidyName, wrongName } from "./names";

const TRIES = [2, 3, 4, 5];

/** A free name that the address suggests. */
function useIdea(kind: ConnectionKind, address: string) {
  const name = nameFrom(address);
  const { data } = useQuery({
    queryKey: ["connection-editor", "idea", kind, name],
    enabled: name !== "",
    gcTime: 0,
    queryFn: async () => {
      for (const idea of [name, ...TRIES.map((n) => `${name.slice(0, 60)}-${n}`)]) if ((await nameAvailable(kind, idea)).available) return idea;
      return "";
    },
  });
  return name ? data : "";
}

/** What the server says of the name, once the typing stops. */
function useAnswer(kind: ConnectionKind, name: string) {
  const settled = useDebounced(name, 350);
  const { data } = useNameAvailable(kind, settled && wrongName(settled) === "" ? settled : "");
  if (settled !== name || !data) return { free: false, taken: undefined };
  return { free: data.available, taken: data.available ? undefined : (data.reason ?? "This name is already in use.") };
}

/** The name, checked while it is typed. */
export function NameField({ kind, address, name, onChange }: { kind: ConnectionKind; address: string; name: string; onChange: (name: string) => void }) {
  const tidy = tidyName(name);
  const answer = useAnswer(kind, tidy);
  const idea = useIdea(kind, useDebounced(address, 500));
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1" onBlur={() => tidy !== name && onChange(tidy)}>
      <TextField
        label="Name" required max={64} missing="Enter a name, such as shop." help="Assistants, automations and personas refer to the connection by this name. It cannot be changed later." value={name} onChange={onChange}
        check={() => wrongName(tidy)} error={answer.taken}
      />
      <div role="status" className="text-xs text-muted-foreground empty:hidden">{answer.free && "This name is available."}</div>
      {!name && idea && <Button type="button" variant="link" className="justify-self-start px-0" onClick={() => onChange(idea)}>Use “{idea}”</Button>}
    </div>
  );
}
