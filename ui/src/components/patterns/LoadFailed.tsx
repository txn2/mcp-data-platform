import { TriangleAlert } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Say } from "@/components/ui/say";

/**
 * "This could not be loaded", where a list or a form would be (#3541, #3545).
 * It is never drawn as an empty list, which would tell someone their work is
 * gone.
 */
export function LoadFailed({ title, children = "Try again in a moment.", onRetry, className }: {
  /** What is missing: "Trash could not be loaded". */
  title: string;
  children?: React.ReactNode;
  onRetry?: () => void;
  className?: string;
}) {
  return (
    <Say error icon={TriangleAlert} title={title} className={className} actions={onRetry && <Button type="button" onClick={onRetry}>Try again</Button>}>
      {children}
    </Say>
  );
}
