import { useOwnHeading } from "@/lib/pageHeading";
import { cn } from "@/lib/utils";

/** The h1 of a page that draws its own. The frame then draws none. */
export function PageTitle({ className, ...props }: React.ComponentProps<"h1">) {
  useOwnHeading();
  return <h1 className={cn("text-xl font-semibold wrap-anywhere", className)} {...props} />;
}
