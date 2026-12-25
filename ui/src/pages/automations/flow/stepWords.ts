import { Download, FileText, History, Send, Upload, type LucideIcon } from "lucide-react";

import type { FlowGraph, FlowStep, StepWords } from "@/api/automations/flow";

// What the pages say about a step.

export type Does = "reads" | "writes" | "makes" | "keeps" | "sends";

export const DOES: Record<Does, { icon: LucideIcon; /** What stands before where it does it. */ where: string; edge: string; fill: string; text: string }> = {
  reads: { icon: Download, where: "Reads from", edge: "border-l-primary", fill: "bg-primary", text: "text-link" },
  writes: { icon: Upload, where: "Writes to", edge: "border-l-warn", fill: "bg-warn", text: "text-warn" },
  sends: { icon: Send, where: "Sends with", edge: "border-l-warn", fill: "bg-warn", text: "text-warn" },
  makes: { icon: FileText, where: "Makes", edge: "border-l-ok", fill: "bg-ok", text: "text-ok" },
  keeps: { icon: History, where: "Uses", edge: "border-l-ok", fill: "bg-ok", text: "text-ok" },
};

/** What the colors of the drawing mean. */
export const LEGEND: [Does, string][] = [["reads", "Reads"], ["writes", "Writes or sends"], ["makes", "Makes a file or keeps something"]];

const OF_KIND: Record<string, Does> = { state: "keeps", save_state: "keeps", notify: "sends", publish: "sends", export: "makes", table: "makes", publish_data: "makes", result: "makes" };

export const doesOf = (step: FlowStep): Does => OF_KIND[step.kind] ?? (step.role === "reads" ? "reads" : "writes");

/** The step in words. One that the server did not put in words has the title from its code. */
export const wordsOf = (step: FlowStep, names: Record<string, StepWords> | undefined): StepWords => names?.[step.id] ?? { name: step.title, on: step.subtitle };

/** What is wrong with code whose steps cannot be shown. */
export const mistakeOf = ({ findings = [] }: Pick<FlowGraph, "findings">) => findings.find((f) => f.severity === "error") ?? findings[0];
