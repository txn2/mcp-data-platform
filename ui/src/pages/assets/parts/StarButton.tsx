import { Star } from "lucide-react";

import { IconButton } from "@/components/ui/button";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";

/** The star beside the name of one thing. */
export function StarButton({ starred, onStar }: { starred: boolean; onStar: (on: boolean, options: { onError: (e: Error) => void }) => void }) {
  const press = () => onStar(!starred, { onError: (e) => toast({ text: `Your favorites could not be updated. ${e.message}` }) });
  return (
    <IconButton label={starred ? "Remove from favorites" : "Add to favorites"} aria-pressed={starred} onClick={press}>
      <Star aria-hidden className={cn(starred ? "fill-current text-foreground" : "text-muted-foreground")} />
    </IconButton>
  );
}
