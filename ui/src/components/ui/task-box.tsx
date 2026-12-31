import { useMemo, type ComponentType } from "react";
import { Square, SquareCheck } from "lucide-react";

import { useLatest } from "@/lib/useLatest";
import { cn } from "@/lib/utils";

const FOCUS = "outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring";

interface BoxProps {
  checked: boolean;
  /** Presses the box. Without it the box is only read. */
  onPress?: (on: boolean) => void;
  className?: string;
}

/** The box of a task in a comment. */
export function TaskBox({ checked, onPress, className }: BoxProps) {
  return <input type="checkbox" aria-label="Task" className={cn("size-4 accent-primary", FOCUS, className ?? "relative top-0.5 mr-1.5")} checked={checked} disabled={!onPress} onChange={(e) => onPress?.(e.currentTarget.checked)} />;
}

/** The box of a task in a document, drawn as a sign whether it can be pressed or not. */
export function TaskSign({ checked, onPress }: BoxProps) {
  const Box = checked ? SquareCheck : Square;
  if (!onPress) return <><Box aria-hidden className="mr-1.5 inline size-4 align-text-bottom text-muted-foreground" /><span className="sr-only">{checked ? "Done: " : "Open: "}</span></>;
  return (
    <span className="relative mr-1.5 inline-block size-4 rounded-xs align-text-bottom has-focus-visible:outline-2 has-focus-visible:outline-solid has-focus-visible:outline-offset-1 has-focus-visible:outline-ring">
      <Box aria-hidden className="block size-4 text-muted-foreground" />
      <TaskBox checked={checked} onPress={onPress} className="absolute inset-0 m-0 cursor-pointer opacity-0" />
    </span>
  );
}

interface PartProps {
  checked?: boolean;
  /** As `rehypeTaskPlaces` leaves it. */
  node?: { position?: { start: { offset?: number } } };
}

/**
 * The box as a part of Markdown, which tells where in the text its item
 * starts. It stays the same part when the page is drawn again, or the box that
 * was pressed would lose the keyboard.
 */
export function useTasks(Box: ComponentType<BoxProps>, onPress?: (at: number, on: boolean) => void) {
  const latest = useLatest(onPress);
  const can = onPress !== undefined;
  return useMemo(() => ({ checked, node }: PartProps) => {
    const at = node?.position?.start.offset;
    return <Box checked={Boolean(checked)} onPress={can && at !== undefined ? (on) => latest.current?.(at, on) : undefined} />;
  }, [Box, can, latest]);
}
