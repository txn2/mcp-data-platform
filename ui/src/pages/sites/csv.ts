/** A table for a spreadsheet. */
export function csvOf(rows: string[][]): string {
  const cell = (text: string) => {
    // A cell that starts like a formula is run by a spreadsheet, and the lines came from anywhere.
    const plain = /^[=+\-@\t\r]/.test(text) ? `'${text}` : text;
    return `"${plain.split('"').join('""')}"`;
  };
  return rows.map((r) => r.map(cell).join(",")).join("\r\n");
}
