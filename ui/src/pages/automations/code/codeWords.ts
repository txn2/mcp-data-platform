import { sayCount } from "@/lib/values";
import type { One } from "../page/useOne";

/** With whose rights the next version runs. It changes with who saves it. */
export function sayRights({ row, nameOf }: Pick<One, "row" | "nameOf">): string {
  if (row.library) return "";
  const owner = row.owner && nameOf(row.owner);
  if (owner === "You") return "It runs with the rights that you have now.";
  return `After you save, it runs with your rights${owner ? `, not with the rights of ${owner}` : ""}.`;
}

export const stays = (one: One) => (one.row.library ? `Version ${sayCount(one.full.contract.version)} stays the newest` : `Version ${sayCount(one.full.contract.version)} keeps running`);

/** The line that a message of the code names, as "weekly.star:12:5" or "line 12". */
export function lineIn(message: string | undefined): number | undefined {
  const found = /\.star:(\d+)|\bline (\d+)/i.exec(message ?? "");
  return found ? Number(found[1] ?? found[2]) : undefined;
}

/** The message without "weekly.star:12:5: " in front: the line stands beside it as a link. */
export const withoutPlace = (message = "") => message.replace(/^\S+\.star:\d+(:\d+)?: */, "");

export const isForm = (source: string) => /^def form_spec\(/m.test(source) && /^def form_submit\(/m.test(source);

/** Why the automation cannot be tried now, or nothing. */
export function whyNoTry({ row }: Pick<One, "row">): string {
  if (row.state === "outdated") return "This automation was replaced. Try the new one instead.";
  return row.state === "off" ? "Turn the automation on before you try it." : "";
}
