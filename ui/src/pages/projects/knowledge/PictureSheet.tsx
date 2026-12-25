import { useMemo, useRef, useState } from "react";

import { uploadPicture } from "@/api/portal/hooks/projectPages";
import { useUploadLimit } from "@/api/portal/hooks/uploadLimit";
import type { NewPicture } from "@/components/MarkdownEditor";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { UploadField } from "@/components/ui/upload-field";
import type { PickItem } from "@/lib/picker";
import type { Picked } from "@/lib/upload";
import { OWN, pictureSource } from "./pageWords";

const ENDINGS = ["png", "jpg", "jpeg", "gif", "webp", "svg"];
const addressOf = (id: string) => `/api/v1/resources/${encodeURIComponent(id)}/content`;
/** "opening-hours.png" is described as "opening hours" until somebody writes better words. */
const wordsOf = (file: string) => file.replace(/\.[^.]+$/, "").replace(/[-_]+/g, " ");

/** The Picture button of the editor: it asks for one, and the text gets it when the sheet closes. */
export function usePicture(project: string) {
  const [asking, setAsking] = useState(false);
  const answer = useRef<(picture: NewPicture | null) => void>(undefined);
  const close = (picture: NewPicture | null) => {
    setAsking(false);
    answer.current?.(picture);
  };
  return {
    ask: () => new Promise<NewPicture | null>((resolve) => { answer.current = resolve; setAsking(true); }),
    sheet: asking && <PictureSheet project={project} onDone={close} />,
  };
}

/** The picture that is chosen, and putting it where the text can show it. */
function useChosen(project: string, onDone: (picture: NewPicture | null) => void) {
  const [file, setFile] = useState<Picked | null>(null);
  const [there, setThere] = useState<PickItem | null>(null);
  const [name, setName] = useState("");
  const [state, setState] = useState<{ busy?: boolean; failure?: string }>({});
  const call = (from: string | undefined) => setName((n) => n || wordsOf(from ?? ""));
  const send = async (picked: File) => {
    const said = name.trim() || wordsOf(picked.name);
    setState({ busy: true });
    try {
      const made = await uploadPicture(project, picked, said);
      onDone({ name: said, address: addressOf(made.id) });
    } catch (e) {
      setState({ failure: (e as Error).message });
    }
  };
  return {
    file, there, name, setName, ...state,
    take: (next: Picked | null) => { setFile(next); setState({}); call(next?.name); },
    choose: (next: PickItem | null) => { setThere(next); call(next?.name); },
    add: () => {
      if (there) onDone({ name: name.trim() || there.name, address: addressOf(there.id) });
      else if (file?.file) void send(file.file);
    },
  };
}

const NotForAll = ({ library = OWN }: { library?: string }) => library !== OWN && <Note tone="warn" title="Not everyone may see it">Only people who can open {library} see this picture.</Note>;

/** Puts a picture in a page: a new file, which the project keeps, or one that is in Resources. */
function PictureSheet({ project, onDone }: { project: string; onDone: (picture: NewPicture | null) => void }) {
  const { file, there, name, busy, failure, ...chosen } = useChosen(project, onDone);
  const maxSize = useUploadLimit();
  const source = useMemo(() => pictureSource(project), [project]);
  return (
    <Sheet
      open
      title="Add a picture"
      dirty={Boolean(file ?? there)}
      busy={busy}
      onClose={() => onDone(null)}
      onSubmit={chosen.add}
      failure={failure && <Note tone="error" title="The picture was not added">{failure} Your text is unchanged.</Note>}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={() => onDone(null)}>Cancel</Button><Button type="submit" busy={busy && "Adding…"} disabled={!file && !there}>Add picture</Button></>}
    >
      <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
        {!there && <UploadField label="A new picture" help="It is saved with the files of this project, so everyone who can open the project sees it." rules={{ maxSize, endings: ENDINGS }} value={file} onChange={chosen.take} />}
        {!file && <PickOneField label="Or one that is in Resources" empty="Choose a picture" source={source} value={there?.id ?? null} onChange={(_, item) => chosen.choose(item)} />}
        <NotForAll library={there?.detail} />
        <TextField label="What it shows" help="Read aloud to people who cannot see it, and shown when it does not load." max={200} value={name} onChange={chosen.setName} />
      </div>
    </Sheet>
  );
}
