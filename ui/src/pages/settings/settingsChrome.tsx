import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { cn } from "@/lib/utils";

// The banners on the cards of a person's own settings.

// A banner spans the full width of the card it sits in.
const bannerClass = "rounded-none px-5";

export function ErrorBanner({
  message,
  onRetry,
}: {
  message: string;
  onRetry?: () => void;
}) {
  return (
    <Note tone="error" className={bannerClass}>
      <div className="flex flex-wrap items-center gap-2">
        <span className="min-w-0 flex-1">{message}</span>
        {onRetry && <Button type="button" variant="outline" onClick={onRetry}>Try again</Button>}
      </div>
    </Note>
  );
}

// WarningBanner states a condition that is saved and accepted but leaves the
// section unable to do its job. It never blocks an edit.
export function WarningBanner({ children, className, ...props }: React.ComponentProps<"div">) {
  return (
    <div {...props}>
      <Note tone="warn" className={cn(bannerClass, className)}>{children}</Note>
    </div>
  );
}
