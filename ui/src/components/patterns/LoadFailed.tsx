import { CircleAlert, RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

// LoadFailed is the one rendering of "this could not be loaded" where a list
// or a form would be (#3541, #3545). It is told apart from EmptyState by its
// solid outline and by its words, because a failed load read as an empty list
// tells someone their work is gone.
export function LoadFailed({
  title,
  children = "Try again in a moment.",
  onRetry,
  className,
}: {
  // title names what is missing: "Trash could not be loaded".
  title: string;
  children?: React.ReactNode;
  onRetry?: () => void;
  className?: string;
}) {
  return (
    <div
      role="alert"
      className={cn(
        "flex flex-col items-center gap-2 rounded-lg border border-destructive px-4 py-8 text-center text-sm text-muted-foreground",
        className,
      )}
    >
      <CircleAlert aria-hidden className="size-5 text-destructive" />
      <div>
        <p className="font-medium text-foreground">{title}</p>
        <p>{children}</p>
      </div>
      {onRetry && (
        <Button type="button" variant="outline" size="sm" onClick={onRetry}>
          <RefreshCw />
          Retry
        </Button>
      )}
    </div>
  );
}
