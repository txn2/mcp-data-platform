/**
 * The folder-path rules, as the browser states them (#1529).
 *
 * The server validates every path again and is the authority; this exists so a
 * person typing a destination is told which rule they broke while they are
 * typing it, rather than after a round trip. The rules and the wording are the
 * ones pkg/resource/path.go applies, so the two answers agree.
 */

export const MAX_PATH_SEGMENTS = 8;
export const MAX_PATH_LENGTH = 200;

const SEGMENT_RE = /^[a-z0-9][a-z0-9-]{0,30}$/;

/**
 * pathProblem states why a folder path cannot be used, or null when it can.
 *
 * Each message names the rule that was broken rather than restating the whole
 * grammar: the person typed one path and needs to know which part of it is the
 * problem.
 */
export function pathProblem(path: string): string | null {
  if (path === "") return "A folder path is required.";
  if (path.startsWith("/") || path.endsWith("/")) {
    return "The path must not start or end with a slash.";
  }
  const parts = path.split("/");
  // Depth before length: a path that breaks both is fixed by removing folders,
  // and naming the character limit would send the person shortening names that
  // were never the problem.
  if (parts.length > MAX_PATH_SEGMENTS) {
    return `The path can be up to ${MAX_PATH_SEGMENTS} folders deep. This path has ${parts.length}.`;
  }
  if (path.length > MAX_PATH_LENGTH) {
    return `The path can have up to ${MAX_PATH_LENGTH} characters. This path has ${path.length}.`;
  }
  return parts.map(segmentProblem).find((problem) => problem !== null) ?? null;
}

const MAX_SEGMENT_LENGTH = 31;

/**
 * folderName is the name a folder typed as `typed` is saved under (#3544): a
 * name the rules accept as it is, and otherwise the same words in lowercase,
 * joined by hyphens. It is empty when nothing typed can be kept.
 */
export function folderName(typed: string): string {
  const name = typed.trim();
  if (SEGMENT_RE.test(name)) return name;
  return name
    .normalize("NFKD")
    .replace(/[\u0300-\u036f'\u2019]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-/, "")
    .slice(0, MAX_SEGMENT_LENGTH)
    .replace(/-$/, "");
}

/** segmentProblem states why one folder name cannot be used, or null. */
function segmentProblem(part: string): string | null {
  if (part === "") return "The path contains an empty folder name.";
  if (part === "." || part === "..") return `"${part}" is not a valid folder name.`;
  if (!SEGMENT_RE.test(part)) {
    return `"${part}" is not valid. Use up to 31 lowercase letters, digits and hyphens, starting with a letter or digit.`;
  }
  return null;
}
