// CodeText is a sentence from the server that names things in backquotes, a
// column or a parameter, each shown in the monospace face.
export function CodeText({ text }: { text: string }) {
  return (
    <>
      {text.split("`").map((part, i) =>
        i % 2 === 1 ? (
          <span key={i} className="font-mono break-all">
            {part}
          </span>
        ) : (
          part
        ),
      )}
    </>
  );
}

// asSentence is a reason the server gives in lower case, usually with no stop,
// as the sentence a notice shows.
export function asSentence(reason: string): string {
  if (!reason) return "";
  return `${reason.charAt(0).toUpperCase()}${reason.slice(1)}${/[.!?]$/.test(reason) ? "" : "."}`;
}
