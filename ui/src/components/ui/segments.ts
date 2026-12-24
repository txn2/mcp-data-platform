// How one control with a few parts looks, whether its parts are tabs or buttons.

export const SEGMENTS = "flex w-fit max-w-full flex-wrap overflow-hidden rounded-md border border-input bg-card";

// The frame takes a pixel on each side, so the whole is as high as a button.
export const SEGMENT = "h-[calc(var(--control-height)-2px)] min-w-control flex-none grow rounded-none border-0 border-l border-l-border px-2.5 text-soft-foreground first:border-l-0 focus-visible:-outline-offset-2 max-md:h-control";
