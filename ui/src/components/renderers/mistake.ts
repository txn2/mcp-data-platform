/** "There is a mistake in the file, near line 3." */
export function mistakeIn(details: string): string {
  const line = /\bline (\d+)/i.exec(details)?.[1];
  return line ? `There is a mistake in the file, near line ${line}.` : "There is a mistake in the file.";
}
