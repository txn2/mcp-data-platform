// Allow versus deny is the persona editor's one colour axis, and it is read on
// five surfaces: the pattern editors, the resolved item rows, the resolution
// trace steps, and the hover highlight that links a rule to the items it
// matches. The two palettes are named once here so a change lands on all of
// them, and so no component restates a class list to say "this is the allow
// colour".
//
// The tints are emerald/rose rather than the theme's semantic tokens because
// allow/deny is not success/failure: a denied tool is a correct outcome, and
// the pair has to stay legible side by side in one list.
export const BUCKET_TINT = {
  allow: {
    text: "text-ok",
    border: "border-ok",
    solid: "bg-ok text-white hover:bg-ok",
    ring: "ring-2 ring-ok",
    edge: "border-l-ok",
    surface:
      "bg-gradient-to-r from-emerald-50/60 to-transparent dark:from-emerald-950/30",
    step: "bg-muted text-ok",
    icon: "text-ok",
    action:
      "text-ok hover:bg-muted",
  },
  deny: {
    text: "text-destructive",
    border: "border-destructive",
    solid: "bg-destructive text-white hover:bg-destructive",
    ring: "ring-2 ring-destructive",
    edge: "border-l-destructive",
    surface:
      "bg-gradient-to-r from-rose-50/60 to-transparent dark:from-rose-950/30",
    step: "bg-error-surface text-destructive",
    icon: "text-destructive",
    action:
      "text-destructive hover:bg-error-surface",
  },
} as const;

export type Bucket = keyof typeof BUCKET_TINT;
