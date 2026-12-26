import { ChevronDown } from "lucide-react";

import type { WorkItem, WorkState } from "@/api/portal/hooks/work";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { cn } from "@/lib/utils";
import { short, stateOf, STATES } from "./workWords";

/** Moving there asks something first. */
const asks = (state: WorkState) => state === "blocked" || state === "closed";

/** The state of an item, which changes it where the reader may. */
export function StateMenu({ item, can, busy, main = false, word: always = false, onState }: {
  item: WorkItem;
  can: boolean;
  busy: boolean;
  /** The button of the item's own page: always with its word. */
  main?: boolean;
  /** Its word is shown on a phone too. */
  word?: boolean;
  onState: (state: WorkState) => void;
}) {
  const { title, icon: Icon, look } = stateOf(item.state);
  const narrow = !main && !always;
  const as = main ? ({ variant: "outline", doing: "Saving…", align: "end", pad: "" } as const) : ({ variant: "ghost", doing: " ", align: "start", pad: "px-1.5" } as const);
  const word = <><Icon aria-hidden className={cn("size-4 shrink-0", look)} /><span className={cn(look, narrow && "max-md:sr-only")}>{title}</span></>;
  if (!can) return <span className="inline-flex h-control shrink-0 items-center gap-1.5 px-1 font-medium max-md:min-w-6">{word}</span>;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant={as.variant} busy={busy && as.doing} aria-label={`Status of ${short(item.title)}: ${title}`} className={cn(as.pad, narrow && "max-md:w-11")}>
          {word}<ChevronDown aria-hidden className={cn("size-3.5", narrow && "max-md:hidden")} />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align={as.align} className="w-52">
        <DropdownMenuRadioGroup value={item.state} onValueChange={(v) => onState(v as WorkState)}>
          {STATES.map((s) => <DropdownMenuRadioItem key={s.id} value={s.id}><s.icon aria-hidden className={s.look} />{s.title}{asks(s.id) && "…"}</DropdownMenuRadioItem>)}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
