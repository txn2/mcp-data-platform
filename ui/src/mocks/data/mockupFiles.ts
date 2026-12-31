import type { Resource } from "@/api/resources/types";
import { MOCKUPS } from "../isMockups";
import { allFiles } from "./fileStore";
import { mockResources } from "./resources";

// The two pictures of the comment in the mockups: a booking page with a
// location that should not be there, and without it (#3731).

const row = (name: string, i: number, on: boolean) => `<g transform="translate(24 ${76 + i * 44})"><rect width="372" height="34" rx="6" fill="${on ? "#fdecea" : "#fff"}" stroke="${on ? "#c0392b" : "#cfd6dd"}"/><circle cx="20" cy="17" r="7" fill="none" stroke="#5b6b7a" stroke-width="2"/><text x="40" y="22" font-family="sans-serif" font-size="14" fill="#1c2733">${name}</text></g>`;
const page = (names: string[]) => `<svg xmlns="http://www.w3.org/2000/svg" width="420" height="270" viewBox="0 0 420 270"><rect width="420" height="270" fill="#f4f6f8"/><text x="24" y="44" font-family="sans-serif" font-size="20" font-weight="700" fill="#1c2733">Where do you want to come?</text>${names.map((n, i) => row(n, i, n === "The Pier")).join("")}</svg>`;

const PICTURES: [string, string[]][] = [["Booking page, before.svg", ["Harbor Street", "Old Mill", "The Pier"]], ["Booking page, after.svg", ["Harbor Street", "Old Mill"]]];

export const bookingPages: Resource[] = PICTURES.map(([name, names], i) => {
  const like = allFiles.find((f) => f.display_name === "Session room 1.png" || f.original_filename === "Session room 1.png")!;
  const content = page(names);
  const made = { ...like, id: `file-booking-${i + 1}`, path: "discussions/web-23", filename: name, original_filename: name, display_name: name, mime_type: "image/svg+xml", size_bytes: content.length, uri: `${like.uri}-${i}` };
  if (MOCKUPS) {
    allFiles.push(made);
    mockResources.content[made.id] = content;
  }
  return made;
});
