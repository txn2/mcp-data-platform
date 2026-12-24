import { Pause, Play } from "lucide-react";

import { Button } from "./button";

/** Play or pause, and where in it the reader is, which can be moved. Times are in seconds. */
export function PlayBar({ playing, onToggle, at, length, step, onMove, off = false }: {
  playing: boolean;
  onToggle: () => void;
  at: number;
  length: number;
  /** How far one press of an arrow key goes. */
  step: number;
  onMove: (to: number) => void;
  off?: boolean;
}) {
  const Icon = playing ? Pause : Play;
  const said = `${at.toFixed(1)} of ${length.toFixed(1)} s`;
  return (
    <div className="flex flex-wrap items-center justify-center gap-x-3 gap-y-1">
      <Button type="button" disabled={off} onClick={onToggle}><Icon aria-hidden />{playing ? "Pause" : "Play"}</Button>
      <input
        type="range"
        aria-label="Position"
        aria-valuetext={said}
        className="h-control w-40 max-w-full cursor-pointer accent-primary max-md:h-11"
        disabled={off}
        min={0}
        max={length}
        step={step}
        value={Math.min(at, length)}
        onChange={(e) => onMove(Number(e.target.value))}
      />
      <span className="min-w-20 text-soft-foreground tabular-nums">{said}</span>
    </div>
  );
}
