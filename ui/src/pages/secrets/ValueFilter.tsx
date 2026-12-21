import { ChevronDown } from "lucide-react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { cn } from "@/lib/utils";

const ANY = "any";
const WAITING = "waiting";

/** ValueFilter narrows the Secrets page to those with no value yet (#3199),
 * drawn as the Project filter beside it is. */
export function ValueFilter({ waiting, onChange }: { waiting: boolean; onChange: (waiting: boolean) => void }) {
  const current = waiting ? "Waiting" : "Any";
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          aria-label={`Value: ${current}`}
          className={cn(
            "inline-flex h-9 items-center gap-1 rounded-md border bg-background px-3 text-sm",
            waiting && "border-primary text-primary",
          )}
        >
          Value: {current}
          <ChevronDown className="size-4" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start">
        <DropdownMenuRadioGroup value={waiting ? WAITING : ANY} onValueChange={(v) => onChange(v === WAITING)}>
          <DropdownMenuRadioItem value={ANY}>Any</DropdownMenuRadioItem>
          <DropdownMenuRadioItem value={WAITING}>Waiting</DropdownMenuRadioItem>
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
