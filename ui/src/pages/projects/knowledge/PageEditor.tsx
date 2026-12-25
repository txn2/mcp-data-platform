import { toastWithUndo } from "@/api/changes";
import { deletePage, readPage, savePage, useChangePages, usePagesRefresh, type OwnPage, type PageWrite } from "@/api/portal/hooks/projectPages";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import type { TreeNode } from "@/lib/treeOrder";
import { usePageTagSource } from "@/pages/knowledge/pages/usePageTagSource";
import { Writing, type Based } from "@/pages/knowledge/parts/Writing";
import { usePicture } from "./PictureSheet";
import { asPlace, fromPlace, PAGE_TEXT_MAX, PAGE_TITLE_MAX, placeSource, short, SUMMARY_MAX, TAGS_MAX, WHO_READS } from "./pageWords";

// A type and not an interface, as the shared editor compares its parts.
type Written = { text: string; title: string; summary: string; under: string; tags: string[] };

const basedOnPage = (p: OwnPage): Based<Written> => ({
  value: { text: p.body, title: p.title, summary: p.summary ?? "", under: p.parent_page_id ?? "", tags: p.tags ?? [] },
  versions: { page: String(p.version) },
});

/** Its place is sent only when it changed, so that a save does not undo somebody's move. */
const writeOf = (v: Written, was: Written): PageWrite => ({ title: v.title.trim(), summary: v.summary.trim(), body: v.text, tags: v.tags, ...(v.under !== was.under && { under: v.under }) });

/** Writes a page of the project: its text, its name and where it stands (#3324). */
export function PageEditor({ project, page, nodes, brief, fresh = false, onDone }: {
  project: string;
  page: OwnPage;
  nodes: TreeNode[];
  brief: boolean;
  /** It was made a moment ago to be written. */
  fresh?: boolean;
  onDone: () => void;
}) {
  const save = useChangePages(project, ({ v, was }: { v: Written; was: Based<Written> }) => savePage(project, page.id, Number(was.versions.page), writeOf(v, was.value)));
  const refresh = usePagesRefresh(project);
  const tags = usePageTagSource();
  const picture = usePicture(project);
  const send = async (v: Written, was: Based<Written>) => {
    const now = await save.mutateAsync({ v, was });
    toastWithUndo("Saved. Assistants use it from now on", () => savePage(project, page.id, now.version, writeOf(was.value, v)), () => void refresh());
  };
  const done = () => {
    onDone();
    if (fresh && save.isIdle && !page.body.trim()) toastWithUndo("The page is there, and empty", () => deletePage(project, page.id), () => void refresh(), "The page was taken back");
  };
  return (
    <>
      <Writing<Written>
        title={fresh ? "New page" : <>Edit <bdi className="font-normal text-muted-foreground">{short(page.title)}</bdi></>}
        label="Text"
        word="page"
        onPicture={picture.ask}
        who={WHO_READS}
        draftKey={`project-page:${page.id}`}
        start={basedOnPage(page)}
        max={PAGE_TEXT_MAX}
        onSend={send}
        onRead={() => readPage(project, page.id).then(basedOnPage)}
        onDone={done}
        refused="You no longer have permission to edit this project. Copy your text before you leave, and ask a Lead to make you a Member."
        read={(v) => [v.title, v.summary, v.text].filter(Boolean).join("\n\n")}
        before={(v, change) => <TextField label="Title" required missing="Give the page a title." max={PAGE_TITLE_MAX} value={v.title} onChange={(title) => change({ title })} />}
        after={(v, change) => (
          <>
            <TextAreaField label="Summary" help="One or two sentences. People and assistants see them when they search." rows={2} max={SUMMARY_MAX} value={v.summary} onChange={(summary) => change({ summary })} />
            {!brief && <PickOneField label="Under" required missing="Choose where it stands." source={placeSource(nodes, page.id)} value={asPlace(v.under)} onChange={(at) => change({ under: fromPlace(at) })} />}
            <PickManyField label="Tags" empty="Add a tag" max={TAGS_MAX} source={tags} value={v.tags} onChange={(chosen) => change({ tags: chosen })} />
          </>
        )}
      />
      {picture.sheet}
    </>
  );
}
