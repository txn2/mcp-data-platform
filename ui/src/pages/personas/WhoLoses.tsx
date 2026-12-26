import { useMembers, type PersonaMember, type PersonaPage, type WhoChanges } from "@/api/admin/hooks/personaPages";
import { EMPTY_LIST } from "@/lib/list";
import { andMore, firstOf, nameOf } from "@/lib/peopleWords";

/** Enough to name everyone of most personas. The question still says how many. */
const READ = 100;
const NAMED = 6;
const FEW = 5;

/**
 * The names of people whom a question counts and the server does not name. They are found among the members,
 * and named only when as many are found as the server counted.
 */
export function WhoLoses({ name, count, loses }: { name: string; count: number; loses: (m: PersonaMember) => boolean }) {
  const { rows } = useMembers(name, EMPTY_LIST, READ);
  const people = rows.filter((m) => m.counted && loses(m)).map(nameOf);
  if (count === 0 || people.length !== count) return null;
  return <span className="block wrap-anywhere">{firstOf(people, NAMED)}.</span>;
}

/** The first of the people who have it now, by name. Empty until they are known. */
export function useFirstPeople({ name, people }: Pick<PersonaPage, "name" | "people">): string[] {
  const { rows } = useMembers(name, EMPTY_LIST, FEW);
  return people > 0 ? rows.filter((m) => m.counted).map(nameOf) : [];
}

const names = (some: { name: string }[], all: number) => andMore(some.map((s) => s.name), all);

/** "Dana Reyes, Sam Ortiz, Ben Both and 2 more lose the persona." and "Priya Shah gets the persona." */
export function sayWho({ gain, gain_first: gaining, lose, lose_first: losing }: WhoChanges): string {
  return [
    lose > 0 && `${names(losing, lose)} ${lose === 1 ? "loses" : "lose"} the persona.`,
    gain > 0 && `${names(gaining, gain)} ${gain === 1 ? "gets" : "get"} the persona.`,
  ].filter(Boolean).join(" ");
}
