import { useState } from "react";

// What somebody looked for before in Resources, in this browser alone.

const KEY = "resources-looked-for";
const KEPT = 5;

function read(): string[] {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(KEY) ?? "[]");
    return Array.isArray(kept) ? kept.filter((w): w is string => typeof w === "string").slice(0, KEPT) : [];
  } catch {
    return [];
  }
}

/** Kept once something that was found is opened: words on the way to others are not worth it. */
export function keepLookedFor(words: string): void {
  const word = words.trim();
  if (word.length < 2) return;
  try {
    localStorage.setItem(KEY, JSON.stringify([word, ...read().filter((w) => w.toLowerCase() !== word.toLowerCase())].slice(0, KEPT)));
  } catch {
    // A browser that keeps nothing has nothing to offer the next time.
  }
}

export const useLookedFor = (): string[] => useState(read)[0];
