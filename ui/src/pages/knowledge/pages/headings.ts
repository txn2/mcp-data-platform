const plain = (heading: string) => heading.replace(/\[([^\]]*)\]\([^)]*\)/g, "$1").replace(/[*_`]/g, "").replace(/\s+/g, " ").trim().toLowerCase();

// "# Title", with or without marks at its end, or a title underlined with = or -.
const FIRST_HEADING = /^(?:[ \t]*\r?\n)* {0,3}(?:#{1,6}[ \t]+(.+?)[ \t]*#*[ \t]*(?:\r?\n|$)|([^\n]+?)[ \t]*\r?\n(?:=+|-+)[ \t]*(?:\r?\n|$))/;

/** The text as it is read under the title: many begin with the title itself, which would then stand there twice. */
export function withoutTitle(text: string, title: string): string {
  const first = FIRST_HEADING.exec(text);
  return first && plain(first[1] ?? first[2]!) === plain(title) ? text.slice(first[0].length) : text;
}

/** The same for a passage, which is on one line and without marks. */
export const afterTitle = (passage: string, title: string) => (passage.toLowerCase().startsWith(`${title.toLowerCase()} `) ? passage.slice(title.length + 1) : passage);

/** The headings of a text, without what stands in code. */
export const headingsOf = (text: string) => [...text.replace(/```[\s\S]*?```/g, "").matchAll(/^#{1,3} (.+)$/gm)].map((m) => m[1]!.replace(/\[([^\]]*)\]\([^)]*\)/g, "$1").replace(/[*`]/g, ""));

const HEADINGS = "h1, h2, h3";

/** Goes to one of them where the text is shown, and takes the cursor there. */
export function goToHeading(text: HTMLElement | null, at: number): void {
  const heading = text?.querySelectorAll<HTMLElement>(HEADINGS)[at];
  if (!heading) return;
  heading.tabIndex = -1;
  heading.focus({ preventScroll: true });
  heading.scrollIntoView({ block: "start" });
}
