import { useEffect, useRef, useState } from "react";
import { Pencil } from "lucide-react";

import { useItemAttributes, type AttributeGroupView } from "@/api/portal/hooks/attributes";
import { AttributeGroupSheet } from "@/components/attributes/AttributeGroupSheet";
import { AttributeRead } from "@/components/attributes/AttributeRead";
import { IconButton } from "@/components/ui/button";
import { Fact } from "./ThingHead";

const LEADS = "Leads only";

/** The attributes of an epic or a work item, after its other facts (#3711). `thing` holds them as they were last read with it. */
export function AttributeFacts({ kind, thing, can }: { kind: "epic" | "work_item"; thing: { id: string; version: number; attributes?: AttributeGroupView[] }; can: boolean }) {
  const { data: card, refetch } = useItemAttributes(kind, thing.id);
  const [open, setOpen] = useState<{ group: string; start: string } | null>(null);
  // Somebody else can change them while the page is open. That raises the version of the item.
  const known = useRef(thing.version);
  useEffect(() => {
    if (known.current === thing.version) return;
    known.current = thing.version;
    void refetch();
  }, [thing.version, refetch]);

  const groups = card?.groups ?? thing.attributes ?? [];
  const edits = can && card?.can_write;
  const now = card?.groups.find((g) => g.key === open?.group);
  return (
    <>
      {groups.flatMap((g) => g.attributes.map((a) => (
        <Fact
          key={`${g.key}.${a.key}`}
          label={a.label}
          sub={a.visibility === "managers" && LEADS}
          change={edits && <IconButton label={`Change ${a.label}`} size="icon-sm" onClick={() => setOpen({ group: g.key, start: a.key })}><Pencil aria-hidden /></IconButton>}
        >
          <AttributeRead view={a} />
        </Fact>
      )))}
      {open && now && <AttributeGroupSheet kind={kind} id={thing.id} group={now} version={card?.version} start={open.start} managers={LEADS} onClose={() => setOpen(null)} />}
    </>
  );
}
