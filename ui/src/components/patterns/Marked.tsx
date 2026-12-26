const plain = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** A name with the typed words marked in it, or the pieces that a search says it found. */
export function Marked({ text, find }: { text: string; find: string | string[] }) {
  const words = [...new Set((typeof find === "string" ? find.trim().split(/\s+/) : find).filter(Boolean))].sort((a, b) => b.length - a.length);
  if (words.length === 0) return <>{text}</>;
  // Splitting on one group puts every match at an odd place.
  const parts = text.split(new RegExp(`(${words.map(plain).join("|")})`, "gi"));
  return (
    <>
      {parts.map((part, i) => (i % 2 ? <mark key={i} className="rounded-[2px] bg-warn-surface text-inherit">{part}</mark> : part))}
    </>
  );
}
