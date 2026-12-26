import { http, HttpResponse } from "msw";

import type { Collection } from "@/api/portal/types";
import { assetNamed, factsFor, ME, ownerOf } from "../data/assetStore";
import { collectionFacts, collectionNamed, collectionOwner } from "../data/collectionStore";
import { bulkAnswer, problem } from "./answers";
import { mockUndo } from "./shared";

// Giving assets and collections to somebody else (#3449, #3450).

interface Sent {
  ids: string[];
  email: string;
  keep_access?: boolean;
}

interface Owned {
  thing: { owner_id: string; owner_email: string };
  facts: { mine: boolean; owner_state?: string; shared?: { people: number } };
  owner: string;
}

async function give(request: Request, find: (id: string) => Owned | undefined) {
  const { ids, email, keep_access = true } = (await request.json()) as Sent;
  if (!email.includes("@")) return problem(400, "choose somebody who has signed in at least once");
  const before = ids.flatMap((id) => find(id) ?? []).map(({ thing, facts }) => ({ thing, facts, was: structuredClone(thing), knew: structuredClone(facts) }));
  const res = bulkAnswer({ action: "owner", ids }, (id) => {
    const found = find(id);
    if (!found) return "the item no longer exists";
    const { thing, facts, owner } = found;
    if (owner === email) return "they own it already";
    const stays = keep_access && (facts.owner_state ?? "person") === "person" ? 1 : 0;
    Object.assign(thing, { owner_id: `user-${email}`, owner_email: email });
    Object.assign(facts, { mine: email === ME, owner_state: "person", shared: { personas: 0, signed_in: false, link: false, ...facts.shared, people: (facts.shared?.people ?? 0) + stays } });
    return undefined;
  });
  const undo = mockUndo(() => before.forEach(({ thing, facts, was, knew }) => { Object.assign(thing, was); Object.assign(facts, knew); }));
  return HttpResponse.json({ ...((await res.json()) as object), undo });
}

const asset = (id: string): Owned | undefined => {
  const a = assetNamed(id);
  return a && { thing: a, facts: factsFor(a), owner: ownerOf(a) };
};
const collection = (id: string): Owned | undefined => {
  const c: Collection | undefined = collectionNamed(id);
  return c && { thing: c as Owned["thing"], facts: collectionFacts(c), owner: collectionOwner(c) };
};

export const ownerHandlers = [
  http.post("/api/v1/admin/assets/owner", ({ request }) => give(request, asset)),
  http.post("/api/v1/admin/collections/owner", ({ request }) => give(request, collection)),
];
