/** Extension to media type, for a file the browser handed over untyped. */
const EXTENSION_TYPES: Record<string, string> = {
  png: "image/png",
  jpg: "image/jpeg",
  jpeg: "image/jpeg",
  gif: "image/gif",
  webp: "image/webp",
  avif: "image/avif",
  svg: "image/svg+xml",
};

/** extensionOf returns a file name's extension, lowercased and without the dot. */
export function extensionOf(name: string): string {
  const dot = name.lastIndexOf(".");
  return dot < 0 ? "" : name.slice(dot + 1).toLowerCase();
}

/**
 * typeFromName names a web image's media type from its extension, or "" when
 * the extension is not one. A file unpacked from an archive arrives untyped,
 * and the upload declares what this returns so the stored type is the image
 * type rather than a generic one.
 */
export function typeFromName(name: string): string {
  return EXTENSION_TYPES[extensionOf(name)] ?? "";
}
