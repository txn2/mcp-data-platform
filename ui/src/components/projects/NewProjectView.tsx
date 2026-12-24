import { useState } from "react";

import { useCreateProject } from "@/api/portal/hooks/projects";
import { Note } from "@/components/ui/say";
import { TextField } from "@/components/ui/text-field";
import { PickerTree } from "@/components/ui/picker-tree";
import { TreeSearch } from "@/components/ui/tree-move";
import { useEscapeFirst } from "@/lib/pickerEscape";
import type { TreeChoice } from "@/lib/pickerTree";
import { toast } from "@/lib/toast";
import { MAX_PROJECT_NAME, nameTaken } from "./projectChange";

const EASY_TO_SEE = 8;

/** What the New project view holds, for the dialog that shows its buttons. */
export function useNewProject(choices: TreeChoice[], onMade: (id: string, name: string) => void) {
  const create = useCreateProject();
  const [name, setName] = useState("");
  const [where, setWhere] = useState("");
  const [error, setError] = useState("");
  const typed = name.trim();
  const ready = typed !== "" && [...typed].length <= MAX_PROJECT_NAME;

  const start = (text: string) => {
    setName(text);
    setWhere("");
    setError("");
  };
  async function make() {
    if (!ready || create.isPending) return;
    if (nameTaken(choices, typed, where)) return setError(`There is already a project called ${typed} here. Choose another name, or put it inside another project.`);
    setError("");
    try {
      const made = await create.mutateAsync({ name: typed, description: "", ...(where && { parent: where }) });
      setName("");
      toast({ text: `Created ${typed}` });
      onMade(made.id, typed);
    } catch (e) {
      setError(`The project was not created. ${e instanceof Error ? e.message : ""}`.trim());
    }
  }
  return { name, typed, where, error, ready, busy: create.isPending, start, make, setName: (v: string) => { setName(v); setError(""); }, setWhere: (v: string) => { setWhere(v); setError(""); } };
}

/** NewProjectView names a project and says what it stands inside (#3296). The person becomes its lead. */
export function NewProjectView({ form, choices }: { form: ReturnType<typeof useNewProject>; choices: TreeChoice[] }) {
  const [text, setText] = useState("");
  useEscapeFirst(text !== "", () => setText(""));
  return (
    <>
      <TextField label="Name" required max={MAX_PROJECT_NAME} help="You become its lead. You can add people and a description later." value={form.name} onChange={form.setName} />
      {form.error && <Note tone="error">{form.error}</Note>}
      {choices.length > EASY_TO_SEE && <TreeSearch noun={{ one: "project to put it inside", many: "projects" }} value={text} onChange={setText} />}
      {choices.length > 0 && (
        <PickerTree
          title="Put it inside"
          none="None (top level)"
          items={choices}
          chosen={new Set([form.where])}
          onChange={(id) => form.setWhere(id)}
          text={text}
          whenNone={<b className="wrap-anywhere">No project matches “{text.trim()}”.</b>}
        />
      )}
    </>
  );
}
