import { useMemo } from "react";

import { useResolvedDark } from "@/stores/theme";
import { FAMILIES } from "./kinds";
import type { Look } from "./paint";

/** The portal's colors for the canvas, which knows no style sheet. */
export function useLook(): Look {
  const dark = useResolvedDark();
  return useMemo(() => {
    const style = getComputedStyle(document.documentElement);
    const color = (name: string) => `hsl(${style.getPropertyValue(`--${name}`).trim()})`;
    return {
      background: color("background"),
      text: color("foreground"),
      quiet: color("muted-foreground"),
      line: color("border"),
      accent: color("primary"),
      error: color("destructive"),
      families: FAMILIES[dark ? "dark" : "light"],
      font: getComputedStyle(document.body).fontFamily || "sans-serif",
    };
  }, [dark]);
}
