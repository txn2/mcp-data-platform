import { useState } from "react";

import { ApiError } from "@/api/admin/client";
import { checkSchema, type CheckedSchema, type SchemaState, type useNewSchema } from "@/api/admin/hooks/connectionSchema";
import { useMutation } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { Result } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { UploadField } from "@/components/ui/upload-field";
import type { Picked } from "@/lib/upload";
import { plural } from "@/lib/values";
import { Difference } from "./Difference";
import { sayChanges } from "./words";

const MB = 1024 * 1024;
const RULES = { maxSize: 16 * MB, endings: ["graphql", "gql", "graphqls", "json", "txt"], endingsSay: "a .graphql, .gql or .json file" };

/** What is certainly not a GraphQL schema, said before it is sent. */
function wrongKind(text: string): string {
  if (!text.trim()) return "It is empty.";
  return /^\s*(\{\s*")?(openapi|swagger)\b/i.test(text) ? "This is a description of another kind of API (OpenAPI), not a GraphQL schema." : "";
}

function Checked({ checked: { operation_count, difference: d } }: { checked: CheckedSchema }) {
  const changes = sayChanges(d);
  return (
    <div className="grid gap-3">
      <Result>The schema can be used: {plural(operation_count, "operation")}</Result>
      {!d.first && <p className="text-muted-foreground">Compared with the one in use: {changes || "the same operations"}.</p>}
      {!d.first && changes && <Difference d={d} todo="" />}
    </div>
  );
}

/** Another schema is in use than the one that this was compared with. */
const isOvertaken = (error: unknown) => error instanceof ApiError && error.status === 409;

/** Checks the text, and keeps the answer while the same text is given. */
function useCheck(name: string) {
  const check = useMutation({
    mutationFn: async ({ file, text }: { file?: File; text: string }) => {
      const schema = file ? await file.text() : text;
      const wrong = wrongKind(schema);
      if (wrong) throw new Error(wrong);
      return { schema, answer: await checkSchema(name, schema) };
    },
  });
  return check;
}

interface Props {
  name: string;
  fresh: ReturnType<typeof useNewSchema>;
  onClose: () => void;
  onUsed: (state: SchemaState) => void;
}

const HOW = [{ value: "file", label: "In a file", help: "Up to 16 MB. Usually it ends in .graphql, .gql or .json." }, { value: "text", label: "I paste the text" }];

/** The text that is given, its check, and using it. */
function useUploading({ name, fresh, onUsed }: Props) {
  const [how, setHow] = useState("file");
  const [file, setFile] = useState<Picked | null>(null);
  const [text, setText] = useState("");
  const check = useCheck(name);
  // Another text has to be checked again.
  const change = <T,>(set: (value: T) => void) => (value: T) => { check.reset(); set(value); };
  const submit = () => {
    if (!check.data) return check.mutate(how === "file" ? { file: file?.file, text: "" } : { text });
    fresh.mutate({ text: check.data.schema, held: check.data.answer.held }, { onSuccess: onUsed, onError: (e) => { if (isOvertaken(e)) check.reset(); } });
  };
  return { how, setHow: change(setHow), file, setFile: change(setFile), text, setText: change(setText), check, submit, dirty: Boolean(file) || text !== "" };
}

function Given({ how, setHow, file, setFile, text, setText, check }: ReturnType<typeof useUploading>) {
  const wrong = check.error?.message;
  return (
    <>
      <RadioField label="Where is the schema?" required value={how} onChange={setHow} options={HOW} />
      {how === "file"
        ? <UploadField label="File" required rules={RULES} value={file} onChange={setFile} error={wrong} />
        : <TextAreaField label="Text of the schema" required missing="Paste the text." code rows={10} example="type Query { … }" help="The schema language of GraphQL, or the saved answer to an introspection query, as JSON." value={text} onChange={setText} error={wrong} />}
    </>
  );
}

const sayFailure = (error: Error | null) => error && (isOvertaken(error) ? "Someone uploaded another schema a moment ago. Check yours again to compare it with that one." : `It was not saved: ${error.message}`);

/** Gives the portal a schema that the API does not give out. It is checked and compared first. */
export function SchemaUpload(props: Props) {
  const { name, fresh, onClose } = props;
  const given = useUploading(props);
  const checked = given.check.data;
  const busy = fresh.isPending;
  return (
    <Sheet
      open
      title="Upload a schema"
      about={name}
      onClose={onClose}
      dirty={given.dirty}
      busy={busy}
      onSubmit={given.submit}
      failure={sayFailure(fresh.error)}
      footer={
        <>
          <span className="mr-auto text-muted-foreground">{checked ? "Assistants use it at once." : "Nothing is changed by the check."}</span>
          <Button type="button" variant="outline" onClick={onClose}>Cancel</Button>
          <Button type="submit" busy={(busy && "Saving…") || (given.check.isPending && "Checking…")}>{checked ? "Use it" : "Check it"}</Button>
        </>
      }
    >
      <Given {...given} />
      {checked && <Checked checked={checked.answer} />}
    </Sheet>
  );
}
