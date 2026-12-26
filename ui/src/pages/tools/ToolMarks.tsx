import { EyeOff, TriangleAlert } from "lucide-react";

import type { ToolRow } from "@/api/admin/hooks/tools";
import type { ToolEffect } from "@/api/admin/hooks/enrichmentRules";
import { cn } from "@/lib/utils";
import { EFFECTS, standing } from "./words";

const SIGN = "size-3.5 shrink-0";

/** What a tool may do to data, in words. */
export function EffectMark({ effect, className }: { effect: ToolEffect; className?: string }) {
  const { word, icon: Icon } = EFFECTS[effect];
  return <span className={cn("inline-flex min-w-0 items-center gap-1.5", className)}><Icon aria-hidden className={SIGN} />{word}</span>;
}

/** Whether assistants see it, and whether it works for them. */
export function StandingMark({ tool }: { tool: Pick<ToolRow, "hidden" | "fails_often"> }) {
  const word = standing(tool);
  if (word === "Visible") return <span className="text-muted-foreground">Visible</span>;
  const Icon = word === "Hidden" ? EyeOff : TriangleAlert;
  return <span className={cn("inline-flex items-center gap-1.5", word === "Fails often" && "text-warn")}><Icon aria-hidden className={SIGN} />{word}</span>;
}
