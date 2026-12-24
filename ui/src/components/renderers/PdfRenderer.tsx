import { useEffect, useRef, useState, type ReactNode } from "react";
import { ArrowLeft, ArrowRight, LockKeyhole } from "lucide-react";
import { Button, IconButton } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Loading } from "@/components/ui/say";
import { DownloadLink, useViewerPlace, ViewerFrame, ViewerSays } from "@/components/ui/viewer";
import { ViewerFind } from "@/components/ui/viewer-find";
import { ZoomTools } from "@/components/ui/viewer-zoom";
import { nextZoom } from "@/lib/fileZoom";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { usePdf, type PasswordAsked } from "./pdf/usePdf";

interface PdfRendererProps {
  contentUrl: string;
  fileName?: string;
  sizeBytes?: number;
}

/** A PDF to read: its pages, how large they are, and the words in them. */
export function PdfRenderer({ contentUrl, fileName, sizeBytes }: PdfRendererProps) {
  const [tries, setTries] = useState(0);
  const pdf = usePdf(contentUrl, tries);
  const { fill } = useViewerPlace();
  const name = fileName || "PDF document";
  const said = saidOf(pdf.pages, sizeBytes);

  return (
    <ViewerFrame
      still
      name={name}
      tools={pdf.ready && <Tools pdf={pdf} />}
      download={<DownloadLink url={contentUrl} name={fileName} short />}
      foot={said && <span>{said}</span>}
      bodyClass={cn("overflow-hidden", !pdf.error && "bg-background", !pdf.error && !fill && "h-[min(80vh,56rem)] max-h-none")}
    >
      {pdf.error ? <Failed reason={pdf.error} onRetry={() => setTries((n) => n + 1)} /> : <Open pdf={pdf} name={name} />}
    </ViewerFrame>
  );
}

/**
 * PDF.js puts its pages inside a box that scrolls and is placed over the whole
 * of the one around it, which is what its styles expect.
 */
function Open({ pdf, name }: { pdf: ReturnType<typeof usePdf>; name: string }) {
  return (
    <>
      <div ref={pdf.containerRef} tabIndex={0} role="group" className="absolute inset-0 overflow-auto outline-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring" aria-label={name}>
        <div className="pdfViewer" />
      </div>
      {pdf.loading && <Over><Loading label="Opening the PDF" className="w-full" /></Over>}
      {pdf.asks && <Over><PasswordForm asks={pdf.asks} /></Over>}
    </>
  );
}

const saidOf = (pages: number, size = 0) => [pages > 0 && plural(pages, "page"), size > 0 && formatBytes(size)].filter(Boolean).join(" · ");

function Tools({ pdf }: { pdf: ReturnType<typeof usePdf> }) {
  return (
    <>
      <PageTools page={pdf.page} pages={pdf.pages} onGo={pdf.goTo} />
      <ZoomTools scale={pdf.scale} fitted={pdf.fitted} onStep={(by) => pdf.scaleTo(nextZoom(pdf.scale, by))} onFit={() => pdf.scaleTo("fit")} onActual={() => pdf.scaleTo(1)} />
      <ViewerFind className="md:ml-auto" countId="pdf-find-count" label="Find in this PDF" value={pdf.query} onChange={pdf.look} at={pdf.matches.current} count={pdf.matches.total} onStep={pdf.step} />
    </>
  );
}

const Over = ({ children }: { children: ReactNode }) => <div className="absolute inset-0 flex justify-center overflow-auto bg-card px-4 py-6">{children}</div>;

const DAMAGED = "the file could not be read as a PDF";

function Failed({ reason, onRetry }: { reason: string; onRetry: () => void }) {
  if (reason === DAMAGED) return <ViewerSays error title="This PDF is damaged" details={reason}>Part of the file is missing. Download it to try it in another program, or ask for it again.</ViewerSays>;
  return <ViewerSays error title="This PDF could not be shown" details={reason} actions={<Button type="button" onClick={onRetry}>Try again</Button>}>Your connection may have dropped. Nothing was changed.</ViewerSays>;
}

/** Back, the page that is shown and can be typed, and on. */
function PageTools({ page, pages, onGo }: { page: number; pages: number; onGo: (page: number) => void }) {
  const [typed, setTyped] = useState<string | null>(null);
  const go = () => {
    const n = Number(typed);
    if (typed?.trim() && Number.isFinite(n)) onGo(n);
    setTyped(null);
  };
  return (
    <div role="group" aria-label="Pages" className="flex items-center gap-1">
      <IconButton label="Previous page" disabled={page <= 1} onClick={() => onGo(page - 1)}><ArrowLeft aria-hidden /></IconButton>
      <label className="flex items-center gap-1.5 text-muted-foreground">
        <span className="max-md:sr-only">Page</span>
        <Input inputMode="numeric" aria-label="Page" className="w-14 text-center text-foreground tabular-nums" value={typed ?? String(page)} onFocus={(e) => e.target.select()} onChange={(e) => setTyped(e.target.value)} onBlur={go} onKeyDown={(e) => { if (e.key === "Enter") go(); }} />
        <span data-testid="pdf-page-indicator" className="whitespace-nowrap tabular-nums">of {pages}</span>
      </label>
      <IconButton label="Next page" disabled={page >= pages} onClick={() => onGo(page + 1)}><ArrowRight aria-hidden /></IconButton>
    </div>
  );
}

/** The password stays in this browser: PDF.js opens the file here, and nothing keeps what was typed. */
function PasswordForm({ asks }: { asks: PasswordAsked }) {
  const [typed, setTyped] = useState("");
  const [trying, setTrying] = useState(false);
  const field = useRef<HTMLInputElement>(null);
  useEffect(() => {
    setTrying(false);
    if (asks.wrong) field.current?.focus();
  }, [asks]);
  const wrong = asks.wrong && !trying;
  return (
    <form
      className="m-auto grid w-full max-w-80 justify-items-center gap-1 text-center"
      onSubmit={(e) => {
        e.preventDefault();
        if (!typed) return field.current?.focus();
        setTrying(true);
        asks.answer(typed);
      }}
    >
      <LockKeyhole aria-hidden className="size-6.5 text-muted-foreground" />
      <h3 className="text-base font-semibold">This file has a password</h3>
      <p className="text-soft-foreground">Type it to open the file here. It is used once and is not saved.</p>
      <label className="mt-3 grid w-full gap-1 text-left">
        <span className="font-semibold">Password</span>
        <Input ref={field} type="password" autoComplete="off" value={typed} aria-invalid={wrong || undefined} aria-describedby={wrong ? "pdf-password-wrong" : undefined} onChange={(e) => setTyped(e.target.value)} />
      </label>
      {wrong && <p id="pdf-password-wrong" role="alert" className="w-full text-left text-xs text-destructive">That password did not open it. Check capitals and try again.</p>}
      <Button type="submit" className="mt-3" busy={trying && "Opening…"}>Open</Button>
    </form>
  );
}
