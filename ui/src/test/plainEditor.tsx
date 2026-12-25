/** Stands in for the Markdown editor, which needs a real browser to be typed in. */
export const plainEditor = {
  MarkdownEditor: ({ label, value, onChange, onSave }: { label?: string; value: string; onChange: (text: string) => void; onSave?: () => void }) => (
    <textarea aria-label={label} value={value} onChange={(e) => onChange(e.target.value)} onKeyDown={(e) => e.key === "s" && e.ctrlKey && onSave?.()} />
  ),
};
