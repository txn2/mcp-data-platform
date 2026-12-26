/** How large a collection shows the pictures of its assets. */
export type PictureSize = "large" | "medium" | "small" | "none";

export const SIZES: { value: PictureSize; label: string; grid: string }[] = [
  { value: "large", label: "Large previews", grid: "md:grid-cols-[repeat(auto-fill,minmax(14rem,1fr))]" },
  { value: "medium", label: "Medium previews", grid: "md:grid-cols-[repeat(auto-fill,minmax(11rem,1fr))]" },
  { value: "small", label: "Small previews", grid: "grid-cols-2 md:grid-cols-[repeat(auto-fill,minmax(8.5rem,1fr))]" },
  { value: "none", label: "No previews", grid: "md:grid-cols-[repeat(auto-fill,minmax(14rem,1fr))]" },
];

export const sizeOf = (value?: string): PictureSize => SIZES.find((s) => s.value === value)?.value ?? "large";
export const gridOf = (size: PictureSize) => SIZES.find((s) => s.value === size)!.grid;

/** What readers see over a section that has no title. */
export const titleOf = (section: { title: string }, i: number) => section.title || `Section ${i + 1}`;
