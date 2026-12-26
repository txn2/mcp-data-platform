import { Star } from "lucide-react";

import { IconButton } from "@/components/ui/button";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";

/** The star beside the name of one thing. */
export function StarButton({ noun, starred, onStar }: { noun: string; starred: boolean; onStar: (on: boolean, options: { onError: (e: Error) => void }) => void }) {
  const press = () => onStar(!starred, { onError: (e) => toast({ text: `The star was not changed. ${e.message}` }) });
  return (
    <IconButton label={starred ? `Take the star off this ${noun}` : `Star this ${noun}, to find it again`} aria-pressed={starred} onClick={press}>
      <Star aria-hidden className={cn(starred ? "fill-current text-foreground" : "text-muted-foreground")} />
    </IconButton>
  );
}
