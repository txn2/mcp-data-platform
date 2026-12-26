import { sayDetail } from "./area";

const WIDE = [{ from: 6, lines: [[0, 20, 240, 48, 5]] }, { from: 10, lines: [[70, 0, 96, 90, 5], [180, 0, 170, 90, 5]] }];
const STREETS = [20, 130, 215].map((x) => [x, 0, x + 10, 90, 3]).concat([[0, 54, 240, 20, 3]]);
const LANES = [40, 55, 110, 150, 198].map((x) => [x, 0, x + 8, 64, 1.5]).concat([8, 34, 60].map((y) => [0, y, 240, y + 8, 1.5]));
const HOUSES = [[25, 6], [44, 24], [112, 12], [134, 38], [152, 14], [200, 30], [58, 40], [116, 52]];
const LINES = [...WIDE, { from: 12, lines: STREETS }, { from: 14, lines: LANES }];

/** A made-up place as a map with that detail draws it. */
export function DetailPicture({ zoom }: { zoom: number }) {
  return (
    <svg viewBox="0 0 240 90" role="img" aria-label={`Example: ${sayDetail(zoom)}`} className="mt-1 w-60 max-w-full rounded-md border">
      <rect width="240" height="90" className="fill-muted" />
      <path d="M0 70Q60 50 120 74T240 60V90H0Z" className="fill-primary/15" />
      {LINES.filter((l) => zoom >= l.from).flatMap((l) => l.lines).map(([x1, y1, x2, y2, w]) => <line key={`${x1} ${y1} ${w}`} x1={x1} y1={y1} x2={x2} y2={y2} strokeWidth={w} className="stroke-card" />)}
      {zoom >= 15 && HOUSES.map(([x, y]) => <rect key={x} x={x! + 3} y={y} width="7" height="6" className="fill-muted-foreground" />)}
    </svg>
  );
}
