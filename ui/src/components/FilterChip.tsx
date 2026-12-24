import { Button } from "@/components/ui/button";

// FilterChip is the shared pill toggle used for source and tag filters across
// the Knowledge hub (search source chips, knowledge-page tag facet). Keeping one
// component means the pressed style and the aria-pressed semantics live in one
// place rather than being hand-rolled per surface.
//
// It is a `ui/button` toggle rather than a `ui/badge`: what it renders is a
// control the reader presses, not a status the row carries.
//
// The pressed face has the color of everything that is chosen, with a border
// of its own, so that one of eight is told apart without comparing them.
export function FilterChip({
  label,
  count,
  active,
  onClick,
}: {
  label: string;
  count?: number;
  active: boolean;
  onClick: () => void;
}) {
  return (
    <Button
      type="button"
      variant="outline"
      onClick={onClick}
      aria-pressed={active}
      className="font-normal aria-pressed:border-primary aria-pressed:bg-selected aria-pressed:font-medium"
    >
      {label}
      {count != null && <span className="text-xs text-muted-foreground tabular-nums">{count}</span>}
    </Button>
  );
}
