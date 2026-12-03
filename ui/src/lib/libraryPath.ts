/** The portal path that opens a library entry: an asset, a collection or a saved view (#2505). */
export function libraryItemPath(item: { kind: string; id: string }): string {
  if (item.kind === "collection") return `/collections/${item.id}`;
  if (item.kind === "view") return `/views/${item.id}`;
  return `/assets/${item.id}`;
}
