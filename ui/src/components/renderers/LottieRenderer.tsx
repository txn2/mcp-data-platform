import { useEffect, useRef, useState } from "react";
import lottie, { type AnimationItem } from "lottie-web/build/player/lottie_light";
import { DownloadLink, ViewerFrame, ViewerSays } from "@/components/ui/viewer";
import { PlayBar } from "@/components/ui/viewer-play";
import { withSession } from "@/lib/desktopApp";
import { mistakeIn } from "./mistake";
import { parseAnimation, readDotLottie, type Animation } from "./lottieSource";

interface Props {
  /** A Lottie JSON source, already read. */
  content?: string;
  /** A dotLottie archive's address, read as bytes. */
  contentUrl?: string;
  fileName?: string;
  /** Draw one still frame filling the container, as a tile does: the last one. */
  still?: boolean;
  /** Called with "" once a still frame is drawn, or with why it is not. */
  onDrawn?: (reason: string) => void;
}

/** The animation, from the text in hand or the archive at contentUrl. */
async function loadAnimation(content: string | undefined, contentUrl: string | undefined): Promise<Animation> {
  if (content !== undefined) return parseAnimation(content);
  if (!contentUrl) throw new Error("there is nothing to play");
  const res = await withSession(() => fetch(contentUrl, { credentials: "same-origin" }));
  if (!res.ok) throw new Error(`the file could not be read (${res.status})`);
  return readDotLottie(new Uint8Array(await res.arrayBuffer()));
}

/** Someone who asked for less movement starts it themselves. */
const wantsStill = () => typeof window.matchMedia === "function" && !!window.matchMedia("(prefers-reduced-motion: reduce)")?.matches;

/**
 * A Lottie animation (#2308), played with play, pause and scrub, or drawn as
 * its last frame for a tile. lottieSource says why nothing it plays runs or
 * fetches.
 */
export function LottieRenderer({ content, contentUrl, fileName, still, onDrawn }: Props) {
  const host = useRef<HTMLDivElement>(null);
  const anim = useRef<AnimationItem | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [playing, setPlaying] = useState(() => !still && !wantsStill());
  const [frame, setFrame] = useState(0);
  const [length, setLength] = useState({ frames: 0, rate: 30 });

  useEffect(() => {
    let cancelled = false;
    setError(null);
    loadAnimation(content, contentUrl)
      .then((data) => {
        if (cancelled || !host.current) return;
        const item = lottie.loadAnimation({
          container: host.current,
          renderer: "svg",
          loop: true,
          autoplay: !still && !wantsStill(),
          animationData: data,
          rendererSettings: { preserveAspectRatio: "xMidYMid meet" },
        });
        anim.current = item;
        const total = Math.max(0, Math.floor(data.op - data.ip));
        setLength({ frames: total, rate: data.fr || 30 });
        item.addEventListener("enterFrame", () => setFrame(Math.floor(item.currentFrame)));
        item.addEventListener("DOMLoaded", () => {
          if (still) {
            item.goToAndStop(Math.max(0, total - 1), true);
            onDrawn?.("");
          }
        });
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        const reason = err instanceof Error ? err.message : String(err);
        setError(reason);
        onDrawn?.(`the animation could not be played: ${reason}`);
      });
    return () => {
      cancelled = true;
      anim.current?.destroy();
      anim.current = null;
    };
  }, [content, contentUrl, still, onDrawn]);

  if (still) return <div ref={host} data-testid="lottie-still" style={{ width: "100%", height: "100%" }} />;
  const name = fileName || "Animation";
  const download = contentUrl && <DownloadLink url={contentUrl} name={fileName} short />;
  if (error) {
    return (
      <ViewerFrame name={name} download={download}>
        <ViewerSays error title="This animation could not be played" details={error}>{mistakeIn(error)} Correct the file or upload a new version.</ViewerSays>
      </ViewerFrame>
    );
  }

  const toggle = () => {
    if (!anim.current) return;
    if (playing) anim.current.pause();
    else anim.current.play();
    setPlaying(!playing);
  };
  const move = (seconds: number) => {
    const to = Math.min(Math.round(seconds * length.rate), Math.max(0, length.frames - 1));
    anim.current?.goToAndStop(to, true);
    setPlaying(false);
    setFrame(to);
  };

  return (
    <ViewerFrame still name={name} download={download} bodyClass="grid content-center justify-items-center gap-3 p-4">
      <div ref={host} data-testid="lottie-player" className="aspect-video max-h-[50vh] w-full max-w-3xl" />
      <PlayBar playing={playing} onToggle={toggle} at={frame / length.rate} length={length.frames / length.rate} step={1 / length.rate} onMove={move} off={length.frames === 0} />
    </ViewerFrame>
  );
}
