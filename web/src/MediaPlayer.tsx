// Playback and waveform adapted from Hangry UI's audio player.
// https://ui.razeev.com/r/audio-player.json
import { useEffect, useRef, useState } from "react";
import {
  Play,
  Pause,
  Volume2,
  VolumeX,
  Maximize,
  Minimize,
  LoaderCircle,
} from "lucide-react";

import { duration } from "./duration";
type Range = { start: number; end: number };

function FramePreview({ src, seconds }: { src: string; seconds: number }) {
  const preview = useRef<HTMLVideoElement>(null);
  const [frame, setFrame] = useState<number>();
  const [failed, setFailed] = useState(false);

  // Seek the preview only after the pointer settles. Never seek the playing video.
  useEffect(() => {
    const timer = setTimeout(() => {
      const video = preview.current;
      if (!video) return;
      if (!video.hasAttribute("src")) video.src = src;
      video.currentTime = seconds;
    }, 75);
    return () => clearTimeout(timer);
  }, [src, seconds]);

  if (failed) return null;
  return (
    <video
      ref={preview}
      muted
      playsInline
      preload="metadata"
      onSeeked={(e) => setFrame(e.currentTarget.currentTime)}
      onLoadedData={(e) => {
        if (!e.currentTarget.seeking) setFrame(e.currentTarget.currentTime);
      }}
      onError={() => setFailed(true)}
      style={{
        display:
          frame !== undefined && Math.abs(frame - seconds) < 0.25
            ? "block"
            : "none",
      }}
    />
  );
}

type Props = { src: string; title: string; audio: boolean };

export function MediaPlayer({ src, title, audio }: Props) {
  const container = useRef<HTMLDivElement>(null);
  const media = useRef<HTMLMediaElement | null>(null);
  const [idle, setIdle] = useState(false);
  const revealOnly = useRef(false);
  const [playing, setPlaying] = useState(false);
  const [waiting, setWaiting] = useState(false);
  const [failed, setFailed] = useState(false);
  const [length, setLength] = useState(0);
  const [buffered, setBuffered] = useState<Range[]>([]);
  const [hover, setHover] = useState<number>();
  const [position, setPosition] = useState(0);
  const [volume, setVolume] = useState(1);
  const [fullscreen, setFullscreen] = useState(false);
  const [fullscreenError, setFullscreenError] = useState(false);
  const Element = audio ? "audio" : "video";
  const time = duration(position) + " / " + duration(length);
  const fraction = length ? position / length : 0;
  const previewTime =
    hover === undefined
      ? undefined
      : Math.min(hover * length, Math.max(0, length - 0.05));
  const label = playing ? "Pause" : "Play";

  useEffect(() => {
    const el = container.current;
    el?.querySelector<HTMLButtonElement>(".transport-play")?.focus({
      preventScroll: true,
    });
    const sync = () => setFullscreen(document.fullscreenElement === el);
    document.addEventListener("fullscreenchange", sync);
    return () => document.removeEventListener("fullscreenchange", sync);
  }, []);

  useEffect(() => {
    const player = container.current;
    if (!player) return;
    let timer: ReturnType<typeof setTimeout>;
    const wake = () => {
      setIdle(false);
      clearTimeout(timer);
      if (playing && !waiting) timer = setTimeout(() => setIdle(true), 3000);
    };
    const events = [
      "pointermove",
      "pointerdown",
      "keydown",
      "focusin",
      "pointerup",
      "pointerleave",
    ];
    for (const event of events) player.addEventListener(event, wake);
    player.addEventListener("playing", wake, true);
    if (playing && !waiting) timer = setTimeout(() => setIdle(true), 3000);
    return () => {
      clearTimeout(timer);
      player.removeEventListener("playing", wake, true);
      for (const event of events) player.removeEventListener(event, wake);
    };
  }, [playing, waiting]);

  // Cached media may reach playback without firing a progress event.
  function syncBuffer(el: HTMLMediaElement) {
    const ranges = el.buffered;
    setBuffered(
      Array.from({ length: ranges.length }, (_, i) => ({
        start: ranges.start(i),
        end: ranges.end(i),
      })),
    );
  }
  async function toggle() {
    const el = media.current;
    if (!el) return;
    if (!el.paused) {
      el.pause();
      return;
    }
    try {
      await el.play();
    } catch (error) {
      if (
        error instanceof DOMException &&
        ["AbortError", "NotAllowedError"].includes(error.name)
      )
        return;
      setFailed(true);
    }
  }
  function seek(value: number) {
    if (!media.current || !length) return;
    const next = Math.max(0, Math.min(length, value));
    media.current.currentTime = next;
    setPosition(next);
  }
  function mute() {
    const el = media.current;
    if (!el) return;
    if (!el.volume) el.volume = 1;
    el.muted = volume > 0;
  }
  async function expand() {
    setFullscreenError(false);
    try {
      if (document.fullscreenElement) await document.exitFullscreen();
      else if (document.fullscreenEnabled)
        await container.current?.requestFullscreen();
      else {
        const video = media.current as HTMLVideoElement & {
          webkitEnterFullscreen?: () => void;
        };
        if (video.webkitEnterFullscreen) video.webkitEnterFullscreen();
        else setFullscreenError(true);
      }
    } catch {
      setFullscreenError(true);
    }
  }
  const timeline = (
    <div className={audio ? "wave-seek" : "timeline"}>
      {audio && (
        <>
          {Array.from({ length: 120 }, (_, i) => (
            <span
              key={i}
              style={{
                height:
                  12 +
                  88 * Math.abs(Math.sin(i * 1.7) * Math.cos(i * 0.095)) +
                  "%",
                background:
                  i + 1 <= fraction * 120
                    ? "var(--accent)"
                    : i < fraction * 120
                      ? `linear-gradient(to right,var(--accent) ${(fraction * 120 - i) * 100}%, #525258 0)`
                      : undefined,
              }}
            />
          ))}
          <i
            className="wave-position"
            aria-hidden="true"
            style={{ left: fraction * 100 + "%" }}
          />
        </>
      )}
      {previewTime !== undefined && (
        <div
          className="seek-preview"
          aria-hidden="true"
          style={{ left: `clamp(30px, ${(hover ?? 0) * 100}%, 100% - 30px)` }}
        >
          {!audio &&
            buffered.some(
              (r) => r.start <= previewTime && previewTime < r.end,
            ) && <FramePreview src={src} seconds={previewTime} />}
          <span>{duration(previewTime)}</span>
        </div>
      )}
      <input
        type="range"
        aria-label="Seek"
        onPointerMove={(e) => {
          if (!length) return;
          const rect = e.currentTarget.getBoundingClientRect();
          setHover(
            Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width)),
          );
        }}
        onPointerLeave={() => setHover(undefined)}
        onPointerCancel={() => setHover(undefined)}
        onPointerUp={(e) => {
          if (e.pointerType === "touch") setHover(undefined);
        }}
        aria-valuetext={time}
        disabled={!length}
        min={0}
        max={length || 1}
        step="any"
        value={position}
        style={{
          backgroundImage: audio
            ? undefined
            : track(fraction, buffered, length),
        }}
        onChange={(e) => seek(e.currentTarget.valueAsNumber)}
        onKeyDown={(e) => {
          if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
            e.preventDefault();
            seek(position + (e.key === "ArrowLeft" ? -5 : 5));
          }
        }}
      />
    </div>
  );
  return (
    <div
      ref={container}
      className="media-player"
      data-idle={idle && playing && !waiting && hover === undefined}
      role="group"
      aria-label={title}
      onKeyDown={(e) => {
        if (
          e.altKey ||
          e.ctrlKey ||
          e.metaKey ||
          e.target instanceof HTMLInputElement
        )
          return;
        if (e.key === "ArrowLeft") seek(position - 5);
        else if (e.key === "ArrowRight") seek(position + 5);
        else if (e.key === "m") mute();
        else if (e.key === "k") void toggle();
        else if (e.key === "f") void expand();
        else return;
        e.preventDefault();
      }}
    >
      <Element
        ref={(el) => {
          media.current = el;
        }}
        src={src}
        aria-label={title}
        autoPlay
        playsInline
        onDurationChange={(e) =>
          setLength(
            Number.isFinite(e.currentTarget.duration)
              ? e.currentTarget.duration
              : 0,
          )
        }
        onProgress={(e) => syncBuffer(e.currentTarget)}
        onTimeUpdate={(e) => {
          setPosition(e.currentTarget.currentTime);
          syncBuffer(e.currentTarget);
        }}
        onVolumeChange={(e) =>
          setVolume(e.currentTarget.muted ? 0 : e.currentTarget.volume)
        }
        onPlaying={() => {
          setWaiting(false);
          setPlaying(true);
        }}
        onWaiting={() => setWaiting(true)}
        onCanPlay={(e) => {
          syncBuffer(e.currentTarget);
          setWaiting(false);
        }}
        onPause={() => {
          setPlaying(false);
          setWaiting(false);
        }}
        onEnded={() => setPlaying(false)}
        onError={() => setFailed(true)}
        hidden={failed}
      />
      {failed ? (
        <p role="status">
          Your browser can’t play this format. Save the file to open it locally.
        </p>
      ) : (
        <>
          {audio && <div className="wave">{timeline}</div>}
          <button
            tabIndex={-1}
            aria-label={label + (audio ? " audio" : " video")}
            className="screen-toggle"
            onPointerDownCapture={(event) => {
              revealOnly.current =
                idle && playing && event.pointerType === "touch";
            }}
            onClick={() => {
              if (!revealOnly.current) void toggle();
              revealOnly.current = false;
            }}
          >
            {waiting ? (
              <LoaderCircle className="buffering" />
            ) : (
              !playing &&
              !audio && (
                <span>
                  <Play fill="currentColor" />
                </span>
              )
            )}
          </button>
          <div className="transport">
            <button
              className="transport-play"
              aria-label={label}
              onClick={toggle}
            >
              {playing ? (
                <Pause fill="currentColor" />
              ) : (
                <Play fill="currentColor" />
              )}
            </button>

            {!audio && timeline}
            <span className="timecode">{time}</span>
            <button onClick={mute} aria-label={volume ? "Mute" : "Unmute"}>
              {volume ? <Volume2 /> : <VolumeX />}
            </button>
            <input
              type="range"
              aria-label="Volume"
              min={0}
              max={1}
              step={0.01}
              value={volume}
              style={{ backgroundImage: track(volume) }}
              onChange={(e) => {
                const el = media.current;
                if (el) {
                  el.volume = e.currentTarget.valueAsNumber;
                  el.muted = false;
                }
              }}
            />
            <button
              aria-label={fullscreen ? "Exit fullscreen" : "Fullscreen"}
              onClick={expand}
            >
              {fullscreen ? <Minimize /> : <Maximize />}
            </button>
          </div>
          {fullscreenError && (
            <p role="status">Fullscreen isn’t available in this browser.</p>
          )}
        </>
      )}
    </div>
  );
}
function track(value: number, ranges: Range[] = [], length = 0) {
  const layers = [
    `linear-gradient(to right, var(--accent) ${value * 100}%,transparent 0)`,
  ];
  if (length)
    for (const { start, end } of ranges) {
      layers.push(
        `linear-gradient(to right,transparent ${(start / length) * 100}%,#909096 0 ${(end / length) * 100}%,transparent 0)`,
      );
    }
  return [...layers, "linear-gradient(#49494e,#49494e)"].join(",");
}
