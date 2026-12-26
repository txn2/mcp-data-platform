import type { PromptDetail } from "@/api/prompts/types";
import type { DetailPageProps } from "@/components/ui/detail";
import { PersonName } from "../parts/PersonName";
import { STATUS } from "../parts/words";

function whose(p: PromptDetail, personaOf: (name: string) => string) {
  if (p.shared_by) return <>Shared by <PersonName email={p.shared_by} /></>;
  if (!p.enabled) return "Assistants do not get it";
  if (p.scope === "global") return "For everyone";
  return p.scope === "persona" ? `For ${p.personas.map(personaOf).join(", ")}` : "Personal";
}

/** How the prompt stands, and who gets it. */
export function standingOf(p: PromptDetail, personaOf: (name: string) => string): Pick<DetailPageProps, "status" | "line"> {
  if (p.system && p.enabled) return { status: { word: "Set up for everyone", tone: "ok" } };
  const off = !p.enabled && !p.shared_by;
  return { status: off ? { word: "Turned off", tone: "off" } : { word: STATUS[p.status] }, line: <span>{whose(p, personaOf)}</span> };
}
