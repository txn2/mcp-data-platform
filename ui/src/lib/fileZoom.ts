// How large a picture or a drawing is shown.

export interface Size {
  width: number;
  height: number;
}

export const ZOOM_STEPS = [0.25, 0.5, 0.75, 1, 1.5, 2, 3, 4, 6, 8];

/** The next step up or down from any size, which need not be a step itself. */
export function nextZoom(scale: number, by: 1 | -1): number {
  const near = 0.005;
  const next = by === 1 ? ZOOM_STEPS.find((s) => s > scale + near) : [...ZOOM_STEPS].reverse().find((s) => s < scale - near);
  return next ?? Math.min(Math.max(scale, ZOOM_STEPS[0]!), ZOOM_STEPS[ZOOM_STEPS.length - 1]!);
}

export const canZoom = (scale: number, by: 1 | -1): boolean => Math.abs(nextZoom(scale, by) - scale) > 0.005;

/** The size at which all of it is in the box. A small one is never made larger. */
export function fitScale(natural: Size, box: Size): number {
  if (!natural.width || !natural.height || !box.width || !box.height) return 1;
  return Math.min(1, box.width / natural.width, box.height / natural.height);
}

/** A diagram whose words would be too small to read starts larger, and is moved around. */
export const startScale = (fit: number): number | null => (fit < 0.6 ? 0.75 : null);

const PX: Record<string, number> = { "": 1, px: 1, pt: 96 / 72, in: 96, cm: 96 / 2.54, mm: 96 / 25.4 };

function length(text: string | null): number {
  const m = /^\s*([\d.]+)(px|pt|in|cm|mm|)\s*$/.exec(text ?? "");
  return m ? Number(m[1]) * PX[m[2]!]! : 0;
}

/** The size a drawing says it has, or null when it says none. */
export function svgSize(svg: Element): Size | null {
  const width = length(svg.getAttribute("width"));
  const height = length(svg.getAttribute("height"));
  if (width && height) return { width, height };
  const box = (svg.getAttribute("viewBox") ?? "").trim().split(/[\s,]+/).map(Number);
  return box.length === 4 && box[2]! > 0 && box[3]! > 0 ? { width: box[2]!, height: box[3]! } : null;
}
