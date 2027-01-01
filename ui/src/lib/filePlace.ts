import { inBase } from "./inApp";
import { canonRef } from "./refScheme";

// Where a file of Resources is read, and how a text names one.

const REF = "mcp:resource:";
const CONTENT = /^\/api\/v1\/resources\/([\w-]+)\/content$/;

/** The page of a file, which is its viewer. It opens only for who may read it. */
export const pageOf = (f: { resource_id: string }) => inBase(`/resources/${encodeURIComponent(f.resource_id)}`);
export const contentOf = (f: { resource_id: string }) => `/api/v1/resources/${encodeURIComponent(f.resource_id)}/content`;

/** The reference a text names a file by. */
export const refOfFile = (id: string) => REF + id;

/** The file that a reference in a text names, written under any scheme of this platform. */
export function placedId(address = ""): string | undefined {
  const ref = canonRef(address);
  const id = ref.startsWith(REF) ? ref.slice(REF.length) : "";
  return /^[\w-]+$/.test(id) ? id : undefined;
}

/** The file that the address of a picture names: by its reference, or by where its content is read, as the editor writes it. */
export const idIn = (address = ""): string | undefined => placedId(address) ?? CONTENT.exec(address)?.[1];
