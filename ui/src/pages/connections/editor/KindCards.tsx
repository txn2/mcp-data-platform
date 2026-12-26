import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { KINDS } from "../words";
import { KIND_ORDER, KIND_WORDS } from "./kindWords";

export function KindIcon({ kind }: { kind: ConnectionKind }) {
  const Icon = KINDS[kind].icon;
  return <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-muted text-soft-foreground"><Icon className="size-4.5" aria-hidden /></span>;
}

/** The first question: what to connect, and what one needs for it (#3470). */
export function KindCards({ onChoose }: { onChoose: (kind: ConnectionKind) => void }) {
  return (
    <SectionCard title="What do you want to connect?">
      <ul className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,15rem),1fr))] gap-2.5">
        {KIND_ORDER.map((kind) => (
          <li key={kind} className="grid">
            <Button type="button" variant="outline" wrap className="h-full items-start justify-start gap-2.5 p-3 font-normal" onClick={() => onChoose(kind)}>
              <KindIcon kind={kind} />
              <span className="grid gap-0.5">
                <span className="font-semibold">{KINDS[kind].label}</span>
                <span>{KIND_WORDS[kind].about}</span>
                <span className="text-xs text-muted-foreground">{KIND_WORDS[kind].need}</span>
              </span>
            </Button>
          </li>
        ))}
      </ul>
    </SectionCard>
  );
}
