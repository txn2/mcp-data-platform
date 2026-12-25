// The small calculation a browser does before a form with a "proof of work"
// is sent, for an administrator who tries one (#3521). The pages of visitors
// have their own copy, /botcheck/solver.js, which asks for its puzzle itself.
// SHA-256 is written out: the one of the browser answers later for each try,
// which would be most of the time that is measured.

const PRIMES = [2, 3, 5, 7, 11, 13, 17, 19, 23, 29, 31, 37, 41, 43, 47, 53, 59, 61, 67, 71, 73, 79, 83, 89, 97, 101, 103, 107, 109, 113, 127, 131, 137, 139, 149, 151, 157, 163, 167, 173, 179, 181, 191, 193, 197, 199, 211, 223, 227, 229, 233, 239, 241, 251, 257, 263, 269, 271, 277, 281, 283, 293, 307, 311];
/** The first 32 bits after the point. */
const fraction = (n: number) => ((n - Math.floor(n)) * 2 ** 32) | 0;
const START = PRIMES.slice(0, 8).map((p) => fraction(Math.sqrt(p)));
const STEP = PRIMES.map((p) => fraction(Math.cbrt(p)));

const turn = (x: number, n: number) => (x >>> n) | (x << (32 - n));

/** The text as blocks of sixteen words, with its length at the end. It has only plain letters. */
function blocksOf(text: string): Int32Array {
  const words = new Int32Array((((text.length + 8) >> 6) + 1) * 16);
  for (let i = 0; i < text.length; i++) words[i >> 2]! |= text.charCodeAt(i) << (24 - (i % 4) * 8);
  words[text.length >> 2]! |= 0x80 << (24 - (text.length % 4) * 8);
  words[words.length - 1] = text.length * 8;
  return words;
}

const w = new Int32Array(64);

function mix(state: number[], block: Int32Array): number[] {
  w.set(block);
  for (let i = 16; i < 64; i++) {
    const [a, b] = [w[i - 15]!, w[i - 2]!];
    w[i] = w[i - 16]! + (turn(a, 7) ^ turn(a, 18) ^ (a >>> 3)) + w[i - 7]! + (turn(b, 17) ^ turn(b, 19) ^ (b >>> 10));
  }
  let [a, b, c, d, e, f, g, h] = state as [number, number, number, number, number, number, number, number];
  for (let i = 0; i < 64; i++) {
    const one = (h + (turn(e, 6) ^ turn(e, 11) ^ turn(e, 25)) + ((e & f) ^ (~e & g)) + STEP[i]! + w[i]!) | 0;
    const two = ((turn(a, 2) ^ turn(a, 13) ^ turn(a, 22)) + ((a & b) ^ (a & c) ^ (b & c))) | 0;
    h = g; g = f; f = e; e = (d + one) | 0;
    d = c; c = b; b = a; a = (one + two) | 0;
  }
  return [a, b, c, d, e, f, g, h].map((x, i) => (x + state[i]!) | 0);
}

/** SHA-256 of a text of plain letters, as eight words. */
export function hashOf(text: string): number[] {
  const words = blocksOf(text);
  let state = START;
  for (let at = 0; at < words.length; at += 16) state = mix(state, words.subarray(at, at + 16));
  return state;
}

/** How many zeros a hash begins with, bit by bit. */
export function zerosOf(hash: number[]): number {
  const at = hash.findIndex((x) => x !== 0);
  return at < 0 ? hash.length * 32 : at * 32 + Math.clz32(hash[at]!);
}

const AT_ONCE = 5000;

/** Solves a puzzle, a few thousand tries at a time so that the page can be used meanwhile. False when it was stopped. */
export async function solve({ token, difficulty }: { token: string; difficulty: number }, stop: AbortSignal): Promise<boolean> {
  for (let n = 0; !stop.aborted; n++) {
    if (zerosOf(hashOf(`${token}~${n}`)) >= difficulty) return true;
    if (n % AT_ONCE === AT_ONCE - 1) await new Promise((go) => setTimeout(go));
  }
  return false;
}
