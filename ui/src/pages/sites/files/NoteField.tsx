import { TextAreaField } from "@/components/ui/text-field";
import { NOTE_MAX } from "../words";

export const NoteField = ({ value, onChange }: { value: string; onChange: (note: string) => void }) => <TextAreaField label="What changed" help="Shown next to the release." rows={2} max={NOTE_MAX} value={value} onChange={onChange} />;
