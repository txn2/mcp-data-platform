import { FULL_PORTAL, type ResolvedPortal } from "@/lib/portalAccess";
import type { MockPersona } from "./access";

// The parts of the portal that a persona opens, as the server names them.

/** Every part, with sharing and messages, which are not in the portal's own settings. */
export const mockAreas = [...Object.keys(FULL_PORTAL).filter((k) => k !== "external"), "sharing", "messages"].sort();

const opens = (p: MockPersona, area: string) => {
  if (p.name === "admin") return area !== "uploads";
  if (area === "sharing") return p.allow_sharing;
  if (area === "messages") return p.message_people;
  const level = p.portal[area as keyof ResolvedPortal];
  return level !== undefined && level !== false && level !== "none";
};

/** The parts that one of these personas opens. */
export const mockAreasOf = (personas: MockPersona[]) => mockAreas.filter((area) => personas.some((p) => opens(p, area)));
