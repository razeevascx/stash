import {
  ChevronLeft,
  ChevronRight,
  ImageIcon,
  Music,
  Film,
  Moon,
  Sun,
  Settings,
  Palette,
  Send,
  Download,
  Server,
} from "lucide-react";
import { SubscriptionEditor } from "./SubscriptionEditor";
import { useBatch } from "./useBatch";
import { BatchActions } from "./BatchActions";
import { post, postBatch } from "./post";
import { URLTools } from "./URLTools";
import { AdvancedOptions } from "./AdvancedOptions";
import { defaults, type Subscription } from "./downloadSettings";
import { ImageViewer } from "./ImageViewer";
import { MediaPlayer } from "./MediaPlayer";
import { duration } from "./duration";
import {
  memo,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";

import { Select } from "./Select";
import { Toaster } from "./hangry/components/toast";
import { toast } from "./hangry/components/toast-store";
import { Lightbox } from "./hangry/components/lightbox";
import {
  fileURL,
  libraryItems,
  mediaType,
  sameFiles,
  titleFor,
  visibleFiles,
  type Media,
  type LibraryItem,
} from "./library";
import { availableIndices, isCancellable, isPausable, isRetryable } from "./queue";
import { Landscape } from "./Landscape";

type Job = {
  File: string;
  Cover: boolean;
  ID: string;
  Title: string;
  Status: string;
  Error: string;
  Mode: string;
  Done: number;
  Size: number;
  Speed: number;
  ETA: number;
};
type Snapshot = {
  performance?: {
    Workers: number;
    Engines: string[] | null;
    Active: number;
    Queued: number;
    Inspecting: number;
    Speed: number;
    InspectMS: number;
    DownloadMS: number;
    ProcessMS: number;
  };
  cookies?: boolean;
  aria?: boolean;
  subscriptions?: Subscription[];
  jobs: Job[];
  files: Media[];
  free: number;
  reserve: number;
};
type Preview = {
  Gallery?: boolean;
  Truncated?: boolean;
  HasThumbnail?: boolean;
  Captions?: { Code: string; Name: string; Auto: boolean }[] | null;
  Playlist?: string;
  Inspection?: string;
  Items?: {
    Format?: string;
    Audio?: boolean;
    Title: string;
    Duration: number;
    Unavailable: boolean;
  }[];
  Title: string;
  Thumb: string;
  Duration: number;
  Source: string;
  Estimates: Record<string, number>;
  Heights: number[];
  Audio: boolean;
  Video: boolean;
};
const libraryDate = new Intl.DateTimeFormat();

const paths = {
  share: "M12 15V3m-4 4 4-4 4 4M5 11H4v10h16V11h-1",
  pencil: "M4 16 16 4a2.83 2.83 0 0 1 4 4L8 20l-5 1z M14 6l4 4",
  check: "m5 12 4 4L19 6",
  subscriptions:
    "M4 4a16 16 0 0 1 16 16M4 10a10 10 0 0 1 10 10M7 19a2 2 0 1 1-4 0 2 2 0 0 1 4 0",
  captions: "M2 4h20v16H2z M10 10H6v4h4m8-4h-4v4h4",
  image: "M3 3h18v18H3z M3 18l6-7 4 4 3-3 5 5 M16 7h1v1h-1z",
  music: "M9 17V5l12-2v12M9 17a3 3 0 1 1-3-3h3m12 1a3 3 0 1 1-3-3h3",
  video: "M3 5h13v14H3z M16 10l6-4v12l-6-4",
  sort: "M8 20V4L4 8m4-4 4 4m4-4v16l-4-4m4 4 4-4",
  filter: "M3 7h4m4 0h10M3 17h10m4 0h4M7 5h4v4H7zM13 15h4v4h-4z",
  disk: "M3 14h18v6H3z M3 14l3-10h12l3 10 M16 17h1",
  paste: "M9 4H5v17h14V4h-4 M9 2h6v5H9z",
  link: "M10 14a5 5 0 0 0 7 0l4-4a5 5 0 0 0-7-7l-2 2 M14 10a5 5 0 0 0-7 0l-4 4a5 5 0 0 0 7 7l2-2",
  download: "M12 3v12m-5-5 5 5 5-5M4 16v5h16v-5",
  search: "M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0m-2 5 6 6",
  folder: "M2 5h8l2 3h10v12H2z M2 11h20",
  trash: "M3 6h18 M9 6V3h6v3 M6 6l1 15h10l1-15M10 10v7m4-7v7",
  play: "M6 3l14 9-14 9z",
  queue: "M3 6h18M3 12h12M3 18h8m8-5v8m-3-3 3 3 3-3",
  close: "M5 5l14 14M19 5 5 19",
};
function Icon({ name }: { name: keyof typeof paths }) {
  return (
    <svg
      width="19"
      height="19"
      aria-hidden="true"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d={paths[name]} />
    </svg>
  );
}
function ShareButton({ id, title }: { id: string; title: string }) {
  const [fallback, setFallback] = useState("");
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), 2200);
    return () => clearTimeout(timer);
  }, [copied]);
  async function share() {
    const url = new URL(fileURL(id), location.origin + location.pathname)
      .href;
    if (navigator.share) {
      try {
        await navigator.share({ title, url });
        return;
      } catch (error) {
        if (error instanceof Error && error.name === "AbortError") return;
      }
    }
    try {
      await navigator.clipboard.writeText(url);
      setCopied(true);
      toast.success("Link copied");
    } catch {
      setFallback(url);
    }
  }
  return (
    <>
      {" "}
      <button
        className="share"
        title={copied ? "Link copied" : "Share link"}
        aria-label={"Share " + title}
        onClick={share}
      >
        <Icon name={copied ? "check" : "share"} />
        <span className="sr-only" role="status">
          {copied ? "Link copied" : ""}
        </span>
      </button>
      {fallback && (
        <dialog
          ref={(dialog) => dialog?.showModal()}
          aria-label="Copy link"
          onClose={() => setFallback("")}
        >
          <form method="dialog">
            <h2>Copy link</h2>
            <input
              readOnly
              value={fallback}
              aria-label="Download link"
              onFocus={(e) => e.target.select()}
            />
            <div>
              <button>Done</button>
            </div>
          </form>
        </dialog>
      )}
    </>
  );
}
function size(n: number) {
  if (n < 0) return "Unknown";
  const i = Math.min(4, Math.floor(Math.log2(Math.max(n, 1)) / 10));
  return +(n / 1024 ** i).toFixed(1) + " " + ["B", "KB", "MB", "GB", "TB"][i];
}
function Performance({ data }: { data: Snapshot }) {
  const [open, setOpen] = useState(false);
  const stats = data.performance;
  if (!stats) return null;
  const engines = stats.Engines?.map((name) =>
    name === "native" ? "Native" : name,
  );
  const seconds = (ms: number) => (ms / 1000).toFixed(1) + " s";
  return (
    <details
      className="card integration-help performance"
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary>Queue performance</summary>
      {open && (
        <>
          <dl>
            <div><dt>Waiting</dt><dd>{stats.Queued}</dd></div>
            <div><dt>Active workers</dt><dd>{stats.Active} / {stats.Workers}</dd></div>
            <div><dt>Inspecting</dt><dd>{stats.Inspecting}</dd></div>
            <div><dt>Reported speed</dt><dd>{size(stats.Speed)}/s</dd></div>
            <div><dt>HTTP engines</dt><dd>{engines?.join(", ") || "Idle"}</dd></div>
          </dl>
          <small>
            Stash time since startup. Concurrent jobs add together. Download
            time includes downloader startup and extraction.
          </small>
          <dl>
            <div><dt>Inspection</dt><dd>{seconds(stats.InspectMS)}</dd></div>
            <div><dt>Download</dt><dd>{seconds(stats.DownloadMS)}</dd></div>
            <div><dt>Processing</dt><dd>{seconds(stats.ProcessMS)}</dd></div>
          </dl>
          <small>
            CPU and memory unavailable for Stash, child processes and the
            container.
          </small>
        </>
      )}
    </details>
  );
}

function Thumbnail({
  file,
  job,
  audio,
}: {
  file?: Media;
  job?: Job;
  audio: boolean;
}) {
  const [coverFailed, setCoverFailed] = useState(false);
  const [frameFailed, setFrameFailed] = useState(false);
  const [visible, setVisible] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const cover = !coverFailed && (file?.Cover || (job?.Cover && job.ID));
  const kind = file && mediaType(file.Name);
  const image = file && kind === "Images";
  const captions = file
    ? kind === "Captions"
    : job?.Mode.match(/^(srt|vtt|txt|ttml|sbv|scc|dfxp):/);
  const frame = !cover && file && !audio && !image && !captions && !frameFailed;
  useEffect(() => {
    if (!frame || visible) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) setVisible(true);
      },
      { rootMargin: "150px" },
    );
    observer.observe(ref.current!);
    return () => observer.disconnect();
  }, [frame, visible]);
  return (
    <div ref={ref} className="thumbnail" aria-hidden="true">
      <Icon
        name={
          captions
            ? "captions"
            : image || job?.Mode === "gallery"
              ? "image"
              : audio
                ? "music"
                : "video"
        }
      />
      {image ? (
        <img loading="lazy" alt="" src={fileURL(file.ID)} />
      ) : cover ? (
        <img
          loading="lazy"
          alt=""
          src={"api/cover/" + cover}
          onError={() => setCoverFailed(true)}
        />
      ) : (
        frame &&
        visible && (
          <video
            muted
            playsInline
            preload="metadata"
            src={fileURL(file.ID)}
            onLoadedMetadata={({ currentTarget: v }) => {
              if (Number.isFinite(v.duration))
                v.currentTime = Math.min(v.duration * 0.1, 10);
            }}
            onError={() => setFrameFailed(true)}
          />
        )
      )}
    </div>
  );
}

function Player({
  file: initial,
  files,
}: {
  file: LibraryItem;
  files: LibraryItem[];
}) {
  const [id, setId] = useState(initial.ID);
  const type = initial.kind;
  const group = files.filter((f) => f.kind === type);
  const file = group.find((f) => f.ID === id) ?? initial;
  const index = group.indexOf(file);
  const title = file.Title;
  const kind = type === "Images" ? "image" : type.toLowerCase();
  function move(step: number) {
    setId(group[(index + step + group.length) % group.length].ID);
  }
  return (
    <>
      <div
        className="viewer-stage"
        data-kind={kind}
        onKeyDown={(e) => {
          if (
            kind !== "image" ||
            group.length < 2 ||
            e.ctrlKey ||
            e.metaKey ||
            e.altKey
          )
            return;
          if (e.key === "ArrowLeft") move(-1);
          else if (e.key === "ArrowRight") move(1);
          else return;
          e.preventDefault();
        }}
      >
        {kind === "image" ? (
          <ImageViewer key={file.ID} src={fileURL(file.ID)} title={title} />
        ) : (
          <MediaPlayer
            key={file.ID}
            src={fileURL(file.ID)}
            title={title}
            audio={type === "Audio"}
          />
        )}
        {group.length > 1 && (
          <>
            <button
              className="viewer-prev"
              aria-label={"Previous " + kind}
              onClick={() => move(-1)}
            >
              <ChevronLeft />
            </button>
            <button
              className="viewer-next"
              aria-label={"Next " + kind}
              onClick={() => move(1)}
            >
              <ChevronRight />
            </button>
          </>
        )}
      </div>
      <div className="player-footer">
        <strong title={title}>{title}</strong>
        <small>
          {file.Name.split(".").pop()?.toUpperCase()} · {size(file.Size)}
        </small>
        <ShareButton id={file.ID} title={title} />
        <a download aria-label="Save" href={fileURL(file.ID, true)}>
          <Icon name="download" />
          <span>Save</span>
        </a>
      </div>
    </>
  );
}
function EditableTitle({
  title,
  onSave,
  onDraft,
}: {
  title: string;
  onSave?: (name: string) => Promise<void>;
  onDraft?: (name: string) => void;
}) {
  const [draft, editTitle] = useState<string>();
  const [saving, setSaving] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const original = useRef(title);
  function cancel() {
    onDraft?.(original.current);
    close();
  }
  function close() {
    editTitle(undefined);
    requestAnimationFrame(() => trigger.current?.focus());
  }
  async function rename() {
    const name = draft?.trim();
    if (!name || saving) return;
    onDraft?.(name);
    if (name === title) {
      close();
      return;
    }
    setSaving(true);
    try {
      if (onSave) await onSave(name);
      close();
      if (onSave) toast.success("Name updated");
    } catch (error) {
      toast.error((error as Error).message);
    } finally {
      setSaving(false);
    }
  }
  return (
    <>
      {draft === undefined ? (
        <button
          ref={trigger}
          className="edit-title"
          title={title}
          aria-label={"Rename " + title}
          onClick={() => {
            original.current = title;
            editTitle(title);
          }}
        >
          <strong>{title}</strong>
          <Icon name="pencil" />
        </button>
      ) : (
        <form
          className="rename"
          onSubmit={(e) => {
            e.preventDefault();
            void rename();
          }}
          onKeyDown={(e) => {
            if (e.key === "Escape" && !saving) cancel();
          }}
        >
          <input
            aria-label="New name"
            autoFocus
            onFocus={(e) => e.target.select()}
            value={draft}
            onChange={(e) => {
              editTitle(e.target.value);
              onDraft?.(e.target.value);
            }}
            disabled={saving}
          />
          <button aria-label="Save name" disabled={saving || !draft.trim()}>
            <Icon name="check" />
          </button>
          <button
            aria-label="Cancel rename"
            disabled={saving}
            type="button"
            onClick={cancel}
          >
            <Icon name="close" />
          </button>
        </form>
      )}
    </>
  );
}
function CardTitle({
  id,
  title,
  format,
  children,
}: {
  title: string;
  id: string;
  format?: string;
  children: React.ReactNode;
}) {
  return (
    <>
      <EditableTitle
        title={title}
        onSave={async (name) => {
          await post("api/rename", { ID: id, Title: name });
        }}
      />
      <small className="metadata">
        {format && <span className="badge">{format.toUpperCase()}</span>}
        <span>{children}</span>
      </small>
    </>
  );
}
const audioFormats = ["audio", "mp3", "m4a", "opus", "flac", "wav"];
const defaultHeights = [2160, 1440, 1080, 720, 480, 360, 240];
const captionFormats = ["srt", "vtt", "txt", "ttml", "sbv", "scc", "dfxp"];
const imageFormats = ["jpg", "png"];
const views = ["Queue", "Library", "Subscriptions"] as const;
const viewKey = "stash:view:" + location.pathname;

function initialView() {
  try {
    const saved = localStorage.getItem(viewKey);
    return views.find((name) => name === saved) ?? views[0];
  } catch {
    return views[0];
  }
}

const preferenceKey = "stash:preferences:" + location.pathname;
function readPreferences() {
  let saved;
  try {
    saved = JSON.parse(localStorage.getItem(preferenceKey) ?? "null");
  } catch {
    /* Private browsing can disable storage. */
  }
  return {
    systemTheme: saved?.systemTheme === true,
    light: saved?.light === true,
    landscape: saved?.landscape !== false,
    advanced: saved?.advanced === true,
    autoStart: saved?.autoStart !== false,
  };
}

type BotStatus = {
  paused?: boolean;
  temporary?: boolean;
  username?: string;
  code?: string;
  paired?: boolean;
  offline?: boolean;
};

function CopyField({ label, action, value }: {
  label: string;
  action: string;
  value: string;
}) {
  const [feedback, setFeedback] = useState("");
  const field = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (!feedback) return;
    const timer = window.setTimeout(() => setFeedback(""), 4000);
    return () => window.clearTimeout(timer);
  }, [feedback]);

  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
      setFeedback("Copied.");
    } catch {
      field.current?.select();
      setFeedback("Use Copy on your device to copy the selected text.");
    }
  }

  return (
    <>
      <input
        ref={field}
        readOnly
        aria-label={label}
        value={value}
        onFocus={(event) => event.target.select()}
      />
      <button type="button" onClick={copy}>{action}</button>
      <small role="status">{feedback}</small>
    </>
  );
}

function ShortcutSettings() {
  const [enabled, setEnabled] = useState<boolean>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const endpoint = new URL("api/shortcuts", document.baseURI).href;

  function change(value?: boolean) {
    setBusy(true);
    setError("");
    void update(value);
  }
  async function update(value?: boolean, signal?: AbortSignal) {
    try {
      const result = await (await post("api/shortcuts/settings", { enabled: value }, signal)).json();
      if (!signal?.aborted) setEnabled(result.enabled);
    } catch {
      if (!signal?.aborted) setError("Could not load or save Apple Shortcuts settings.");
    } finally {
      if (!signal?.aborted) setBusy(false);
    }
  }
  useEffect(() => {
    const controller = new AbortController();
    void update(undefined, controller.signal);
    return () => controller.abort();
  }, []);
  return (
    <>
      <PreferenceSwitch
        label="Apple Shortcuts"
        description="Save shared links to the Shortcuts folder."
        checked={!!enabled}
        disabled={busy || enabled === undefined}
        onChange={change}
      />
      {error && (
        <div className="bot-connect">
          <small role="alert">{error}</small>
          <button type="button" onClick={() => change()}>Retry</button>
        </div>
      )}
      {enabled && (
        <div className="bot-connect">
          <CopyField label="Shortcuts endpoint" action="Copy URL" value={endpoint} />
          <details className="integration-help">
            <summary>Set up the Share Sheet</summary>
            <ol>
              <li>Create <strong>Save to Stash</strong> in Shortcuts. Enable <strong>Show in Share Sheet</strong> and accept URLs.</li>
              <li>Add <strong>Get Contents of URL</strong>. Paste the address above and choose <strong>POST</strong>.</li>
              <li>Set the <strong>X-Stash</strong> header to <strong>1</strong>. In the JSON body, add a Text field named <strong>URL</strong> and select <strong>Shortcut Input</strong>.</li>
              <li>Add <strong>Show Result</strong> to see the number queued.</li>
            </ol>
            <small>Use an address your device can reach. Anyone with Stash access can queue up to 50 files per request.</small>
          </details>
        </div>
      )}
    </>
  );
}

function TelegramSettings() {
  const [status, setStatus] = useState<BotStatus>();
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const connected = !!status?.username;
  useEffect(() => {
    if (busy || editing || status?.paired) return;
    const controller = new AbortController();
    let timer: number;
    async function refresh() {
      try {
        const result = await (
          await post("api/telegram", { action: "status" }, controller.signal)
        ).json();
        if (controller.signal.aborted) return;
        setStatus(result);
        setError("");
        if (result.code) timer = window.setTimeout(refresh, 3000);
      } catch {
        if (!controller.signal.aborted) {
          setError("Could not load Telegram settings. Retrying…");
          timer = window.setTimeout(refresh, 5000);
        }
      }
    }
    void refresh();
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [busy, editing, status?.paired]);
  async function change(
    action: "connect" | "disconnect" | "storage" | "pause" | "resume",
    params?: { token?: string; temporary?: boolean },
  ) {
    setBusy(true);
    setError("");
    try {
      setStatus(await (await post("api/telegram", { action, ...params })).json());
      setEditing(false);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not update the bot.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <section aria-labelledby="integrations-heading">
      <h3 id="integrations-heading">
        <Send size={17} />
        Integrations
      </h3>
      <ShortcutSettings />
      <PreferenceSwitch
        label="Telegram bot"
        description={
          connected
            ? `@${status?.username} · ${status?.paused ? "Paused" : status?.paired ? "Paired" : "Awaiting pairing"}`
            : "Download links from a private chat."
        }
        checked={(connected && !status?.paused) || editing}
        disabled={!status || busy}
        onChange={(value) => {
          if (connected) {
            void change(value ? "resume" : "pause");
            return;
          }
          setEditing(value);
          setError("");
        }}
      />
      {editing && (
        <form
          className="bot-connect"
          onSubmit={(e) => {
            e.preventDefault();
            const form = e.currentTarget;
            const token = String(new FormData(form).get("token"));
            form.reset();
            void change("connect", { token });
          }}
        >
          <small>
            Create a dedicated bot with{" "}
            <a href="https://t.me/BotFather" target="_blank" rel="noreferrer">
              @BotFather
            </a>
            . Anyone with access to Stash can manage this integration.
          </small>
          <input
            type="password"
            name="token"
            autoComplete="off"
            placeholder="Bot token"
            aria-label="Bot token"
            required
            disabled={busy}
          />
          <button type="submit" className="primary" disabled={busy}>
            {busy ? "Checking…" : "Connect"}
          </button>
        </form>
      )}
      {status?.code && (
        <div className="bot-connect">
          <small>
            <a
              href={`https://t.me/${encodeURIComponent(status.username ?? "")}?start=${encodeURIComponent(status.code)}`}
              target="_blank"
              rel="noreferrer"
            >
              Open Telegram
            </a>{" "}
            and press <strong>Start</strong>, or send this command.
          </small>
          <CopyField
            key={status.code}
            label="Telegram pairing command"
            action="Copy code"
            value={`/start ${status.code}`}
          />
          <small>The code expires after 10 minutes. Keep it private.</small>
        </div>
      )}
      {status?.paired && !status.paused && (
        <PreferenceSwitch
          label="Save Telegram downloads to Library"
          description={
            status?.temporary
              ? "Files are deleted after sending, even if delivery fails."
              : "Saved in the Telegram folder. Files over 50 MB stay in the Library."
          }
          checked={!status?.temporary}
          disabled={busy}
          onChange={(save) => void change("storage", { temporary: !save })}
        />
      )}
      {status?.paused && (
        <div className="bot-connect">
          <small>Token saved. Queued downloads and replies continue.</small>
          <details className="integration-help">
            <summary>Remove bot</summary>
            <small>This deletes the saved token and pairing.</small>
            <button type="button" disabled={busy} onClick={() => void change("disconnect")}>
              Remove bot
            </button>
          </details>
        </div>
      )}
      {status?.offline && (
        <small className="bot-note">
          Telegram is unavailable. Retrying… Check that only Stash is running
          this bot.
        </small>
      )}
      {error && (
        <small className="bot-note" role="alert">
          {error}
        </small>
      )}
    </section>
  );
}

function PreferenceSwitch({
  label,
  description,
  disabled,
  checked,
  onChange,
}: {
  label: string;
  description?: string;
  disabled?: boolean;
  checked: boolean;
  onChange: (value: boolean) => void;
}) {
  return (
    <label>
      <span>
        {label}
        {description && <small>{description}</small>}
      </span>
      <input
        type="checkbox"
        role="switch"
        disabled={disabled}
        aria-label={label}
        checked={checked}
        onChange={(e) => onChange(e.target.checked)}
      />
    </label>
  );
}

const LibraryCards = memo(function LibraryCards({
  files,
  libraryBatch,
  busy,
  confirmDelete,
}: {
  files: LibraryItem[];
  libraryBatch: ReturnType<typeof useBatch>;
  busy: boolean;
  confirmDelete: (file: Media) => void;
}) {
  return files.map((f) => (
    <article className="card tile file" key={f.ID}>
      {libraryBatch.toggle(f.ID, f.Title)}
      <div className="tile-head">
        <Thumbnail file={f} audio={f.kind === "Audio"} />
        {f.kind !== "Captions" && (
          <Lightbox
            className={
              f.kind === "Images"
                ? "image-preview"
                : "play-overlay"
            }
            alt={f.Title}
            triggerLabel={
              f.kind === "Images" ? "View image" : "Play"
            }
            trigger={
              f.kind === "Images" ? (
                <></>
              ) : (
                <span>
                  <Icon name="play" />
                </span>
              )
            }
          >
            <Player file={f} files={files} />
          </Lightbox>
        )}
      </div>
      <div className="grow">
        <CardTitle
          id={f.ID}
          title={f.Title}
          format={f.Name.split(".").pop()}
        >
          {size(f.Size)} ·{" "}
          {libraryDate.format(f.Date * 1000)}
        </CardTitle>
      </div>
      <div className="actions">
        <a
          aria-label={"Save " + f.Name}
          download
          href={fileURL(f.ID, true)}
        >
          <Icon name="download" />
          Save
        </a>
        <ShareButton id={f.ID} title={f.Title} />
        <button
          className="danger"
          disabled={busy}
          aria-label={"Delete " + f.Name}
          onClick={() => confirmDelete(f)}
        >
          <Icon name="trash" />
        </button>
      </div>
    </article>
  ));
});

export default function App() {
  const [preferences, setPreferences] = useState(readPreferences);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const preferencesDialog = useRef<HTMLDialogElement>(null);
  const [systemLight, setSystemLight] = useState(
    () => matchMedia("(prefers-color-scheme: light)").matches,
  );
  useEffect(() => {
    const query = matchMedia("(prefers-color-scheme: light)");
    const sync = () => setSystemLight(query.matches);
    query.addEventListener("change", sync);
    return () => query.removeEventListener("change", sync);
  }, []);
  const light = preferences.systemTheme ? systemLight : preferences.light;
  const themeLabel = light ? "Switch to dark mode" : "Switch to light mode";
  useLayoutEffect(() => {
    document
      .querySelector('meta[name="theme-color"]')
      ?.setAttribute("content", light ? "#f8f7f5" : "#101011");
    document.documentElement.dataset.theme = light ? "light" : "dark";
    try {
      localStorage.setItem(preferenceKey, JSON.stringify(preferences));
    } catch {
      /* Keep settings in memory. */
    }
  }, [preferences, light]);
  const [data, setData] = useState<Snapshot>({
    jobs: [],
    files: [],
    free: -1,
    reserve: 0,
  });
  const [online, connect] = useState(false);
  const [url, setUrl] = useState("");
  const [names, setNames] = useState<Record<number, string>>({});
  const [preview, show] = useState<Preview>();
  const lastEntry = useRef<number | null>(null);
  const [selectedVideos, selectVideos] = useState<Set<number>>(new Set());
  const [extras, setExtras] = useState({
    Metadata: false,
    Chapters: false,
    Artwork: false,
    Rate: "",
    Subtitle: "",
  });
  const folderDialog = useRef<HTMLDialogElement>(null);
  const [downloadSettings, setSettings] = useState(defaults);
  const folderChoices = useMemo(() => {
    const choices = new Set([
      "", "Videos", "Music", "Podcasts", "Courses", "Clips", "Images",
      downloadSettings.Folder,
    ]);
    for (const { Name } of data.files) {
      const slash = Name.indexOf("/");
      if (slash > 0 && !Name.startsWith("@")) choices.add(Name.slice(0, slash));
    }
    return [...choices, "/custom"];
  }, [data.files, downloadSettings.Folder]);
  const settings = { ...downloadSettings, Paused: !preferences.autoStart };
  const [password, setPassword] = useState("");
  const [cookieRefresh, refreshCookies] = useState(0);
  const [advanced, setAdvanced] = useState(preferences.advanced);
  const [preferredMode, choose] = useState("best");
  const [imageSize, setImageSize] = useState("original");
  const [imageFormat, setImageFormat] = useState("original");
  const [codec, setCodec] = useState("");
  const [bitrate, setBitrate] = useState("");
  const [captionSource, setCaptionSource] = useState("");
  const [container, setContainer] = useState("original");
  const [language, setLanguage] = useState("");
  const [error, warn] = useState("");
  const [libraryQuery, searchLibrary] = useState("");
  const [subscriptionQuery, searchSubscriptions] = useState("");
  const [view, setView] = useState(initialView);
  useEffect(() => {
    try {
      localStorage.setItem(viewKey, view);
    } catch {
      // Keep tabs usable when the browser blocks storage.
    }
  }, [view]);
  const [filter, setFilter] = useState("All files");
  const [order, setOrder] = useState("Newest");
  const [selected, selectFile] = useState<Media>();
  const input = useRef<HTMLInputElement>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  const alertDialog = useRef<HTMLDialogElement>(null);
  const [question, setQuestion] = useState<{
    title: string;
    message: string;
    label: string;
    resolve: (accepted: boolean) => void;
  }>();
  function ask(title: string, message: string, label: string) {
    return new Promise<boolean>((resolve) => {
      setQuestion({ title, message, label, resolve });
      alertDialog.current?.showModal();
    });
  }
  const cancelAllDialog = useRef<HTMLDialogElement>(null);
  const subscriptions = view === "Subscriptions";
  const queue = view === "Queue";
  const query = subscriptions ? subscriptionQuery : libraryQuery;
  const search = subscriptions ? searchSubscriptions : searchLibrary;
  const term = query.trim().toLowerCase();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    const stream = new EventSource("events?compact=1");
    let last: Map<string, string> | undefined;
    let previousFiles: Media[] | undefined;
    stream.onmessage = (e) => {
      const update: Omit<Snapshot, "files"> & { files?: Media[] } = JSON.parse(e.data);
      const next: Snapshot = { ...update, files: update.files ?? previousFiles ?? [] };
      if (last)
        for (const job of next.jobs) {
          if (!last.has(job.ID) || last.get(job.ID) === job.Status) continue;
          if (job.Status === "failed")
            toast.error("Download failed", { description: job.Error });
        }
      if (previousFiles && sameFiles(previousFiles, next.files)) {
        next.files = previousFiles;
      } else if (previousFiles) {
        const known = new Set(previousFiles.map((file) => file.ID));
        const added = next.files.filter((file) => !known.has(file.ID));
        if (added.length === 1)
          toast.success("Download complete", { description: titleFor(added[0]) });
        else if (added.length > 1)
          toast.success(added.length + " files added to Library");
      }
      previousFiles = next.files;
      last = new Map(next.jobs.map((job) => [job.ID, job.Status]));
      setData(next);
      connect(true);
    };
    stream.onerror = () => connect(false);
    return () => stream.close();
  }, []);
  const directImage = /\.(jpe?g|png|gif|webp|avif)$/i.test(
    url.trim().split(/[?#]/)[0],
  );
  const requestGallery = preferredMode === "gallery" || directImage;
  const gallery = requestGallery || !!preview?.Gallery;
  const useCookies = !!data.cookies && settings.Cookies;
  useEffect(() => {
    if (!url.trim()) return;
    const controller = new AbortController();
    const timer = setTimeout(async () => {
      try {
        const p: Preview = await (
          await post(
            "api/inspect",
            {
              URL: url.trim(),
              Password: requestGallery ? "" : password,
              Mode: requestGallery ? "gallery" : "",
              Options: { Cookies: useCookies },
            },
            controller.signal,
          )
        ).json();
        if (!controller.signal.aborted) {
          show(p);
          lastEntry.current = null;
          selectVideos(new Set(availableIndices(p)));
          setLanguage(p.Captions?.[0]?.Code ?? (p.Playlist ? "en" : ""));
        }
      } catch (e) {
        if (!controller.signal.aborted) warn((e as Error).message);
      }
    }, 450);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [url, password, useCookies, cookieRefresh, requestGallery]);
  function edit(value: string) {
    if (!value || (url && value !== url)) setPassword("");
    resetInspection();
    setUrl(value);
  }
  async function updateCookies(file?: File) {
    if (file && file.size > 4 * 1024 * 1024) {
      toast.error("Choose a cookies.txt file up to 4 MB.");
      return;
    }
    const action = file ? (data.cookies ? "Replace" : "Upload") : "Remove";
    if (
      !(await ask(
        action + " cookies?",
        file
          ? "Only upload cookies for sites you trust. Everyone using this Stash server can use the session."
          : "New downloads and subscriptions using these cookies will lose access. Running downloads may keep their copy.",
        action,
      ))
    )
      return;
    setBusy(true);
    try {
      await post(file ? "api/cookies" : "api/remove-cookies", file);
      setData((prev) => ({ ...prev, cookies: !!file }));
      setSettings((prev) => ({ ...prev, Cookies: !!file }));
      resetInspection();
      refreshCookies((n) => n + 1);
      toast.success(file ? "Cookies uploaded and enabled" : "Cookies removed");
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function act(path: string, body: object = {}) {
    setBusy(true);
    try {
      let response: Response;
      try {
        response = await post(path, body);
      } catch (e) {
        const msg = (e as Error).message;
        if (!msg.startsWith("Already downloaded")) throw e;
        if (!(await ask("Download another copy?", msg, "Download"))) return;
        response = await post(path, { ...body, Confirm: true });
      }
      if (path === "api/add" || path === "api/playlist") {
        edit("");
        setView("Queue");
        if (path === "api/playlist") {
          const result = await response.json();
          const message = `Queued ${result.Added} download${result.Added === 1 ? "" : "s"}`;
          if (result.Skipped)
            toast.warning(message, {
              description: `Skipped ${result.Skipped} due to limits or duplicates.`,
            });
          else toast.success(message);
        } else toast.success("Download queued");
      } else if (path.startsWith("files/")) toast.success("File deleted");
      else {
        if (path === "api/retry") setView("Queue");
        if (path === "api/subscribe") {
          searchSubscriptions("");
          setView("Subscriptions");
        }
        const messages: Record<string, string> = {
          "api/subscribe": "Watching for new playlist videos",
          "api/unsubscribe": "Subscription removed",
          "api/check-subscription": "Subscription check requested",
          "api/clear": "Queue entry cleared",
          "api/retry": "Retry queued",
          "api/resume": "Download queued to resume",
          "api/pause": "Pause requested",
          "api/pause-all": "Pausing all queued and downloading items",
          "api/resume-all": "All paused downloads queued to resume",
          "api/cancel-all": "Cancelling all unfinished downloads",
          "api/cancel": "Cancellation requested",
        };
        if (messages[path]) toast.info(messages[path]);
      }
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const low = data.free < data.reserve;
  const showJobFiles = queue && data.jobs.length > 0;
  const byFilename = useMemo(() => {
    const index = new Map<string, Media>();
    if (showJobFiles) {
      for (const file of data.files) index.set(file.Name, file);
    }
    return index;
  }, [showJobFiles, data.files]);
  const library = useMemo(
    () => (view === "Library" ? libraryItems(data.files) : []),
    [view, data.files],
  );
  const files = useMemo(
    () => visibleFiles(library, filter, term, order),
    [library, filter, term, order],
  );
  const confirmDelete = useCallback((file: Media) => {
    selectFile(file);
    dialog.current?.showModal();
  }, []);
  const queueBatch = useBatch(),
    libraryBatch = useBatch(),
    feedBatch = useBatch();
  const batchProps = { ask, disabled: busy || !online };
  const active = data.jobs;
  const retryable = active.filter(isRetryable);
  const failedCount = retryable.filter((job) => job.Status === "failed").length;
  const cancelledCount = retryable.length - failedCount;
  const breakdown = [
    failedCount && failedCount + " failed",
    cancelledCount && cancelledCount + " cancelled",
  ]
    .filter(Boolean)
    .join(" · ");
  const feeds = (data.subscriptions ?? []).filter((feed) =>
    feed.Title.toLowerCase().includes(term),
  );
  function addSubscription() {
    if (gallery) {
      edit("");
      choose("best");
    }
    setView("Queue");
    setAdvanced(true);
    requestAnimationFrame(() => input.current?.focus());
  }
  async function handleBulk(action: "retry" | "clear") {
    const targets = retryable;
    if (
      action === "clear" &&
      !(await ask(
        "Clear these downloads?",
        breakdown + ". This removes the entries from the queue.",
        "Clear all",
      ))
    )
      return;
    setBusy(true);
    try {
      const { failed, reason } = await postBatch(action, targets);
      const count = targets.length - failed.size;
      const result =
        (action === "retry" ? "Queued" : "Cleared") +
        " " +
        count +
        " of " +
        targets.length +
        (targets.length === 1 ? " download" : " downloads");
      if (reason) toast.warning(result, { description: reason });
      else toast.success(result);
    } finally {
      setBusy(false);
    }
  }
  const canPauseAll = active.some(isPausable);
  const canResumeAll = active.some((j) => j.Status === "paused");
  const cancellable = active.filter(isCancellable);
  const available = availableIndices(preview);
  const allSelected =
    available.length > 0 && selectedVideos.size === available.length;
  const heights = preview?.Heights ?? defaultHeights;
  const tracks = preview?.Captions ?? [];
  const trackLabels = new Map(tracks.map((track) => {
    const name = track.Name.replace(/ *\(auto-generated\)$/i, "");
    const label = name === track.Code ? name : name + " (" + track.Code + ")";
    return [track.Code, label + (track.Auto ? " · Auto" : "")];
  }));
  const trackCodes = Array.from(trackLabels.keys());
  const playlistTracks = !!preview?.Playlist && !gallery;
  const supported =
    !preview ||
    (audioFormats.includes(preferredMode)
      ? preview.Audio
      : imageFormats.includes(preferredMode)
        ? preview.HasThumbnail
        : captionFormats.includes(preferredMode)
          ? tracks.length > 0 || playlistTracks
          : preview.Video &&
            (preferredMode === "best" ||
              preferredMode === "worst" ||
              heights.includes(Number(preferredMode))));
  const mode = gallery
    ? "gallery"
    : supported
      ? preferredMode
      : preview?.Video
        ? "best"
        : "audio";
  const audio = audioFormats.includes(mode);
  const captions = captionFormats.includes(mode);
  const image = imageFormats.includes(mode);
  const singleImage =
    preview?.Gallery && preview.Items?.length === 1
      ? preview.Items[0]
      : undefined;
  const type = gallery
    ? "Gallery"
    : audio
      ? "Audio"
      : image
        ? "Thumbnail"
        : captions
          ? "Captions"
          : "Video";
  const canEmbed = audio || type === "Video";
  const canArtwork =
    ((type === "Video" && container !== "original") ||
      (audio && ["mp3", "m4a", "flac", "opus"].includes(mode))) &&
    (!preview || preview.Playlist || preview.HasThumbnail);
  const bitrates =
    mode === "mp3"
      ? ["", "320", "192", "128"]
      : mode === "m4a"
        ? ["", "192", "128"]
        : [];
  const options = {
    Codec: type === "Video" && container !== "ios" ? codec : "",
    Bitrate: bitrates.includes(bitrate) ? Number(bitrate) : 0,
    CaptionSource:
      captions ||
      (type === "Video" && tracks.some((t) => t.Code === extras.Subtitle))
        ? captionSource
        : "",
    ImageSize: gallery && imageSize !== "original" ? Number(imageSize) : 0,
    ImageFormat: gallery && imageFormat !== "original" ? imageFormat : "",
    Folder: settings.Folder.trim(),
    Prefix: settings.Prefix.trim(),
    Start: canEmbed ? settings.Start.trim() : "",
    End: canEmbed ? settings.End.trim() : "",
    Split: canEmbed && settings.Split,
    Sponsor: canEmbed && settings.Sponsor,
    Limit: Number(settings.Limit),
    Preset: canEmbed ? settings.Preset : "",
    Cookies: useCookies,
    Downloader: !gallery && data.aria ? settings.Downloader : "",
    Rate: extras.Rate,
    Metadata: canEmbed && extras.Metadata,
    Chapters: canEmbed && extras.Chapters,
    Artwork: !!canArtwork && extras.Artwork,
    Subtitle:
      type === "Video" && tracks.some((t) => t.Code === extras.Subtitle)
        ? extras.Subtitle
        : "",
  };
  const automaticOptions = { ...options, Paused: settings.Paused };
  const output = captions
    ? mode + ":" + language
    : type === "Video" && container !== "original"
      ? container + ":" + mode
      : mode;
  const queueDialog = useRef<HTMLDialogElement>(null);
  const bulk = (
    <div className="batch-actions">
      <button
        aria-haspopup="dialog"
        onClick={() => queueDialog.current?.showModal()}
      >
        Queue actions
      </button>
      <dialog
        ref={queueDialog}
        aria-labelledby="queue-actions-title"
        className="queue-actions"
      >
        <h2 id="queue-actions-title">Queue actions</h2>
        <button
          onClick={() => {
            queueDialog.current?.close();
            queueBatch.setIds(new Set());
          }}
        >
          Select items
        </button>
        {cancellable.length > 1 && canPauseAll && (
          <button
            disabled={busy || !online}
            onClick={() => {
              queueDialog.current?.close();
              void act("api/pause-all");
            }}
          >
            Pause all
          </button>
        )}
        {cancellable.length > 1 && canResumeAll && (
          <button
            disabled={busy || low || !online}
            onClick={() => {
              queueDialog.current?.close();
              void act("api/resume-all");
            }}
          >
            Resume all
          </button>
        )}
        {retryable.length > 0 && (
          <>
            <small>{breakdown}</small>
            <button
              disabled={busy || low || !online}
              onClick={() => {
                queueDialog.current?.close();
                void handleBulk("retry");
              }}
            >
              Retry all
            </button>
            <button
              className="cancel-all"
              disabled={busy || !online}
              onClick={() => {
                queueDialog.current?.close();
                void handleBulk("clear");
              }}
            >
              Clear all
            </button>
          </>
        )}
        {cancellable.length > 1 && (
          <button
            className="cancel-all"
            disabled={busy || !online}
            onClick={() => {
              queueDialog.current?.close();
              cancelAllDialog.current?.showModal();
            }}
          >
            Cancel all
          </button>
        )}
        <button onClick={() => queueDialog.current?.close()}>Close</button>
      </dialog>
    </div>
  );
  function resetInspection() {
    show(undefined);
    warn("");
    selectVideos(new Set());
    setNames({});
  }
  return (
    <>
      <header>
        <div className="wrap top">
          <h1>
            <img src="./favicon.svg" alt="" />
            Stash
          </h1>
          <nav aria-label="Downloads">
            {views.map((name) => (
              <button
                key={name}
                aria-pressed={name === view}
                onClick={() => setView(name)}
              >
                <Icon
                  name={
                    name === "Library"
                      ? "folder"
                      : name === "Queue"
                        ? "queue"
                        : "subscriptions"
                  }
                />
                {name}
                {name !== "Subscriptions" && (
                  <b>
                    {name === "Library" ? data.files.length : active.length}
                  </b>
                )}
              </button>
            ))}
          </nav>
          <div className="nav-tools">
            <button
              title={themeLabel}
              aria-label={themeLabel}
              onClick={() =>
                setPreferences({
                  ...preferences,
                  systemTheme: false,
                  light: !light,
                })
              }
            >
              {light ? <Moon /> : <Sun />}
            </button>
            <button
              title="Settings"
              aria-label="Settings"
              aria-haspopup="dialog"
              onClick={() => {
                setSettingsOpen(true);
                preferencesDialog.current?.showModal();
              }}
            >
              <Settings />
            </button>
          </div>
        </div>
      </header>
      <main className="wrap">
        <section className="composer">
          {preferences.landscape && <Landscape lightMode={light} />}
          <div className="input url">
            <Icon name={queue ? "link" : "search"} />
            <input
              ref={input}
              key={view}
              aria-label={queue ? "Media URL" : "Search " + view.toLowerCase()}
              type={queue ? "url" : "search"}
              placeholder={
                queue
                  ? gallery
                    ? "Paste a gallery or image link…"
                    : "Paste a link or playlist…"
                  : subscriptions
                    ? "Search subscriptions…"
                    : "Search library…"
              }
              value={queue ? url : query}
              onChange={(e) =>
                queue ? edit(e.target.value) : search(e.target.value)
              }
            />
            {(queue ? url : query) ? (
              <button
                aria-label={queue ? "Clear link" : "Clear search"}
                onClick={() => {
                  if (queue) edit("");
                  else search("");
                  input.current?.focus();
                }}
              >
                <Icon name="close" />
              </button>
            ) : (
              queue && (
                <button
                  onClick={async () => {
                    try {
                      edit(await navigator.clipboard.readText());
                    } catch {
                      toast.error(
                        "Clipboard unavailable. Paste directly in the link field.",
                      );
                    }
                  }}
                >
                  <Icon name="paste" />
                  Paste
                </button>
              )
            )}
            {subscriptions && (
              <button className="add-subscription" onClick={addSubscription}>
                Add playlist
              </button>
            )}
            {view === "Library" && (
              <div className="toolbar">
                <span role="status">
                  {files.length} {files.length === 1 ? "file" : "files"}
                </span>
                <Select
                  label="Filter by media type"
                  icon={<Icon name="filter" />}
                  value={filter}
                  onChange={setFilter}
                  options={[
                    "All files",
                    "Video",
                    "Audio",
                    "Images",
                    "Captions",
                  ]}
                />
                <Select
                  label="Sort library"
                  icon={<Icon name="sort" />}
                  value={order}
                  onChange={setOrder}
                  options={["Newest", "Oldest", "Name", "Largest"]}
                />
              </div>
            )}
            {queue && (
              <div className="options">
                <Select
                  showLabel
                  label="Download type"
                  display={(v) =>
                    v === "Gallery" && singleImage ? "Image" : v
                  }
                  value={type}
                  options={
                    directImage || (preview?.Gallery && !requestGallery)
                      ? ["Gallery"]
                      : [
                          ...(!preview || gallery || preview.Video
                            ? ["Video"]
                            : []),
                          ...(!preview || gallery || preview.Audio
                            ? ["Audio"]
                            : []),
                          ...(!preview || gallery || preview.HasThumbnail
                            ? ["Thumbnail"]
                            : []),
                          ...(!preview ||
                          gallery ||
                          playlistTracks ||
                          tracks.length
                            ? ["Captions"]
                            : []),
                          "Gallery",
                        ]
                  }
                  onChange={(v) => {
                    if ((v === "Gallery") !== gallery) resetInspection();
                    choose(
                      v === "Gallery"
                        ? "gallery"
                        : v === "Video"
                          ? "best"
                          : v === "Audio"
                            ? "audio"
                            : v === "Thumbnail"
                              ? "jpg"
                              : "srt",
                    );
                  }}
                />
                {type === "Video" && (
                  <Select
                    showLabel
                    label="Quality"
                    value={mode}
                    onChange={choose}
                    options={["best", ...heights.map(String), "worst"]}
                    display={(v) =>
                      v === "best"
                        ? "Best quality"
                        : v === "worst"
                          ? "Lowest quality"
                          : "Up to " + v + "p"
                    }
                  />
                )}
                {bitrates.length > 0 && (
                  <Select
                    showLabel
                    label="Audio bitrate"
                    value={bitrates.includes(bitrate) ? bitrate : ""}
                    options={bitrates}
                    onChange={setBitrate}
                    display={(v) => (v ? v + " kbps" : "Best quality")}
                  />
                )}
                {captions && playlistTracks && (
                  <label className="dropdown language-input">
                    <span className="field-label">Caption language</span>
                    <input
                      aria-label="Caption language"
                      value={language}
                      placeholder="en"
                      maxLength={40}
                      onChange={(e) => setLanguage(e.target.value)}
                    />
                  </label>
                )}
                {captions && preview && !playlistTracks && (
                  <Select
                    showLabel
                    label="Caption language"
                    options={trackCodes}
                    value={language}
                    onChange={setLanguage}
                    display={(v) => trackLabels.get(v) ?? v}
                  />
                )}
                {gallery ? (
                  <>
                    <Select
                      showLabel
                      label="Quality"
                      value={imageSize}
                      options={["original", "2160", "1080", "720", "480"]}
                      display={(v) =>
                        v === "original"
                          ? "Original size"
                          : "Up to " + v + " px"
                      }
                      onChange={(v) => {
                        setImageSize(v);
                        if (v !== "original" && imageFormat === "original")
                          setImageFormat(
                            ["JPG", "JPEG"].includes(singleImage?.Format ?? "")
                              ? "jpg"
                              : "png",
                          );
                      }}
                    />
                    <Select
                      showLabel
                      label="Format"
                      value={imageFormat}
                      options={["original", "jpg", "png"]}
                      display={(v) =>
                        v === "original" ? "Original" : v.toUpperCase()
                      }
                      onChange={(v) => {
                        setImageFormat(v);
                        if (v === "original") setImageSize("original");
                      }}
                    />
                  </>
                ) : (
                  <Select
                    showLabel
                    label="Format"
                    value={type === "Video" ? container : mode}
                    onChange={type === "Video" ? setContainer : choose}
                    options={
                      audio
                        ? audioFormats
                        : image
                          ? imageFormats
                          : captions
                            ? captionFormats
                            : ["original", "mp4", "mkv", "ios"]
                    }
                    display={(v) =>
                      v === "ios"
                        ? "iOS compatible"
                        : v === "audio" || v === "original"
                          ? "Original"
                          : v.toUpperCase()
                    }
                  />
                )}
                <Select
                  showLabel
                  label="Save to folder"
                  value={settings.Folder}
                  onChange={(Folder) => {
                    if (Folder === "/custom") {
                      folderDialog.current?.showModal();
                    } else {
                      setSettings({ ...downloadSettings, Folder });
                    }
                  }}
                  options={folderChoices}
                  display={(s) =>
                    s === "/custom" ? "New folder…" : s || "Default"
                  }
                />
                <button
                  className="advanced-toggle"
                  aria-expanded={advanced}
                  onClick={() => setAdvanced(!advanced)}
                >
                  <Icon name="filter" /> Advanced options
                </button>
                <button
                  className="primary"
                  disabled={
                    !preview ||
                    (captions && !language.trim()) ||
                    busy ||
                    low ||
                    !online ||
                    Object.entries(names).some(
                      ([i, name]) =>
                        (!preview.Playlist || selectedVideos.has(Number(i))) &&
                        !name.trim(),
                    ) ||
                    (!!preview.Playlist && !selectedVideos.size)
                  }
                  onClick={() =>
                    preview?.Playlist
                      ? act("api/playlist", {
                          ID: preview.Playlist,
                          Mode: output,
                          Options: options,
                          Password: gallery ? "" : password,
                          Indices: [...selectedVideos],
                          Titles: Object.fromEntries(
                            Object.entries(names).filter(([i]) =>
                              selectedVideos.has(Number(i)),
                            ),
                          ),
                        })
                      : act("api/add", {
                          Inspection: preview?.Inspection,
                          URL: url.trim(),
                          Mode: output,
                          Options: options,
                          Password: gallery ? "" : password,
                          Title: names[0],
                        })
                  }
                >
                  <Icon name="download" />
                  Download
                </button>
              </div>
            )}
          </div>
          {queue && (
            <div role="status" className={error ? "error" : "loading"}>
              {error || (!preview && url.trim() ? "Inspecting link…" : "")}
            </div>
          )}
          {queue && (
            <>
              {preview && (
                <div className="card preview">
                  <div className="row">
                    {preview.Thumb && (
                      <img
                        key={preview.Thumb}
                        alt=""
                        loading="lazy"
                        decoding="async"
                        src={preview.Thumb}
                        onError={(event) => { event.currentTarget.hidden = true; }}
                      />
                    )}
                    <div>
                      {preview.Playlist && !singleImage ? (
                        <strong title={preview.Title}>{preview.Title}</strong>
                      ) : (
                        <EditableTitle
                          title={
                            names[0] ?? singleImage?.Title ?? preview.Title
                          }
                          onDraft={(name) => setNames({ 0: name })}
                        />
                      )}
                      <small>
                        {singleImage?.Format ?? preview.Source}
                        {preview.Duration > 0 &&
                          " · " + duration(preview.Duration)}
                        {preview.Estimates[mode] > 0 &&
                          " · About " + size(preview.Estimates[mode])}
                      </small>
                    </div>
                    {preview.Items && !singleImage && (
                      <div className="selection">
                        <span role="status">
                          {selectedVideos.size}/{available.length}
                          <span> selected</span>
                        </span>
                        <PreferenceSwitch
                          label="Select all"
                          checked={allSelected}
                          disabled={busy || !available.length}
                          onChange={(checked) =>
                            selectVideos(new Set(checked ? available : []))
                          }
                        />
                      </div>
                    )}
                  </div>
                  {preview.Items && !singleImage && (
                    <fieldset className="playlist" disabled={busy}>
                      <legend className="sr-only">
                        Choose items to download
                      </legend>
                      {preview.Truncated && (
                        <small>Showing the first 200 images.</small>
                      )}
                      <div className="entries">
                        {preview.Items.map((item, i) => (
                          <div
                            className="entry"
                            key={preview.Playlist + "-" + i}
                          >
                            <button
                              type="button"
                              className="entry-cover"
                              aria-label={names[i] ?? item.Title}
                              aria-pressed={selectedVideos.has(i)}
                              disabled={item.Unavailable}
                              onClick={(event) => {
                                const next = new Set(selectedVideos);
                                const start = event.shiftKey
                                  ? (lastEntry.current ?? i)
                                  : i;
                                const remove = next.has(i);
                                for (const n of available) {
                                  if (
                                    n < Math.min(i, start) ||
                                    n > Math.max(i, start)
                                  )
                                    continue;
                                  if (remove) next.delete(n);
                                  else next.add(n);
                                }
                                lastEntry.current = i;
                                selectVideos(next);
                              }}
                            >
                              {item.Audio ? (
                                <Music />
                              ) : preview.Gallery ? (
                                <ImageIcon />
                              ) : (
                                <Film />
                              )}
                              {!item.Unavailable && !item.Audio && (
                                <img
                                  alt=""
                                  loading="lazy"
                                  decoding="async"
                                  src={
                                    "api/preview/" + preview.Playlist + "/" + i
                                  }
                                  onError={(e) => {
                                    e.currentTarget.hidden = true;
                                  }}
                                />
                              )}
                              <span className="entry-index">{i + 1}</span>
                              {(item.Unavailable ||
                                item.Format ||
                                item.Duration > 0) && (
                                <span className="entry-info">
                                  {item.Unavailable
                                    ? "Unavailable"
                                    : item.Format || duration(item.Duration)}
                                </span>
                              )}
                            </button>
                            {item.Unavailable ? (
                              <strong>{item.Title}</strong>
                            ) : (
                              <EditableTitle
                                title={names[i] ?? item.Title}
                                onDraft={(name) =>
                                  setNames((prev) => ({ ...prev, [i]: name }))
                                }
                              />
                            )}
                          </div>
                        ))}
                      </div>
                    </fieldset>
                  )}
                </div>
              )}
              {advanced && (
                <AdvancedOptions
                  value={settings}
                  change={(next) => {
                    if (settings.Cookies !== next.Cookies) resetInspection();
                    if (settings.Paused !== next.Paused)
                      setPreferences({
                        ...preferences,
                        autoStart: !next.Paused,
                      });
                    setSettings(next);
                  }}
                  password={password}
                  setPassword={(value) => {
                    resetInspection();
                    setPassword(value);
                  }}
                  gallery={gallery}
                  media={canEmbed}
                  playlist={!!preview?.Playlist}
                  cookies={data.cookies}
                  updateCookies={updateCookies}
                  aria={data.aria}
                  busy={busy || !online}
                  subscribe={() =>
                    act("api/subscribe", {
                      ID: preview?.Playlist,
                      Mode: output,
                      Options: automaticOptions,
                      Subscription: {
                        Minutes: Number(settings.Minutes || 60),
                        Filter: settings.Filter,
                        SkipMembers: settings.SkipMembers,
                      },
                    })
                  }
                  bulk={
                    <URLTools
                      disabled={busy || !online}
                      empty={!active.length}
                      mode={output}
                      options={automaticOptions}
                    />
                  }
                >
                  {type === "Video" && container !== "ios" && (
                    <Select
                      showLabel
                      label="Preferred video codec"
                      options={["", "h264", "h265", "av1", "vp9"]}
                      value={codec}
                      onChange={setCodec}
                      display={(v) =>
                        v === "h264"
                          ? "H.264"
                          : v === "h265"
                            ? "H.265 (HEVC)"
                            : v.toUpperCase() || "Auto"
                      }
                    />
                  )}
                  {(captions || (type === "Video" && tracks.length > 0)) && (
                    <Select
                      showLabel
                      label="Caption source"
                      options={["", "prefer-auto", "manual", "auto"]}
                      value={captionSource}
                      onChange={setCaptionSource}
                      display={(v) =>
                        v === "manual"
                          ? "Manual only"
                          : v === "auto"
                            ? "Automatic only"
                            : v === "prefer-auto"
                              ? "Prefer automatic"
                              : "Prefer manual"
                      }
                    />
                  )}
                  <Select
                    showLabel
                    label="Speed limit"
                    value={extras.Rate}
                    onChange={(Rate) => setExtras({ ...extras, Rate })}
                    options={["", "500K", "1M", "2M", "5M", "10M"]}
                    display={(v) =>
                      v
                        ? v.slice(0, -1) + " " + v.slice(-1) + "B/s"
                        : "Unlimited"
                    }
                  />
                  {type === "Video" && tracks.length > 0 && (
                    <Select
                      showLabel
                      label="Embed subtitles"
                      value={options.Subtitle}
                      onChange={(Subtitle) =>
                        setExtras({ ...extras, Subtitle })
                      }
                      options={["", ...trackCodes]}
                      display={(v) => trackLabels.get(v) ?? "Off"}
                    />
                  )}
                  {canEmbed && (
                    <div className="embed-choices">
                      {(["Metadata", "Chapters", "Artwork"] as const).map(
                        (key) =>
                          key === "Artwork" && !canArtwork ? null : (
                            <label key={key}>
                              <input
                                type="checkbox"
                                role="switch"
                                checked={extras[key]}
                                onChange={(e) =>
                                  setExtras({
                                    ...extras,
                                    [key]: e.target.checked,
                                  })
                                }
                              />
                              {key === "Artwork"
                                ? "Embed cover art"
                                : key === "Metadata"
                                  ? "Embed metadata"
                                  : "Embed chapters"}
                            </label>
                          ),
                      )}
                    </div>
                  )}
                </AdvancedOptions>
              )}
              {audio && (
                <small>
                  {mode !== "audio"
                    ? "Converts audio to " +
                      mode.toUpperCase() +
                      " when needed."
                    : "Keeps the source audio codec when possible."}
                </small>
              )}
            </>
          )}
          {online && low && (
            <p role="alert">
              Free up space to keep {size(data.reserve)} in reserve.
            </p>
          )}
        </section>
        <Toaster />
        {subscriptions ? (
          <section aria-label="Subscriptions" className="list">
            <BatchActions
              {...batchProps}
              scope="Subscriptions"
              rows={feeds}
              batch={feedBatch}
            />
            {!feeds.length && (
              <div className="card empty">
                <Icon name="subscriptions" />
                <h2>
                  {term ? "No matching subscriptions" : "No subscriptions yet"}
                </h2>
                {term ? (
                  <button onClick={() => search("")}>Clear search</button>
                ) : (
                  <p>
                    Add a playlist and choose Subscribe in Advanced options to
                    queue new videos automatically.
                  </p>
                )}
              </div>
            )}
            {feeds.map((f) => (
              <article key={f.ID} className="card subscription">
                {feedBatch.toggle(f.ID, f.Title)}
                <strong title={f.Title}>{f.Title}</strong>
                <span>{f.Status}</span>
                <small>
                  {f.Disabled
                    ? "Checks paused"
                    : f.Next > 0
                      ? "Next check " + new Date(f.Next * 1000).toLocaleString()
                      : "Checking now…"}
                </small>
                <div className="actions">
                  <button
                    disabled={busy || !online || !f.Next || f.Disabled}
                    onClick={() => act("api/check-subscription", { ID: f.ID })}
                  >
                    Check now
                  </button>
                  <SubscriptionEditor feed={f} disabled={busy || !online} />
                  <button
                    disabled={busy || !online}
                    onClick={async () => {
                      if (
                        await ask(
                          "Unsubscribe?",
                          "Stop checking " +
                            f.Title +
                            " for new videos? Queued downloads and saved files will stay.",
                          "Unsubscribe",
                        )
                      )
                        await act("api/unsubscribe", { ID: f.ID });
                    }}
                  >
                    Unsubscribe
                  </button>
                </div>
              </article>
            ))}
          </section>
        ) : queue ? (
          <section aria-label={view}>
            <Performance data={data} />
            {queueBatch.ids ? (
              <BatchActions
                {...batchProps}
                scope="Queue"
                rows={active}
                batch={queueBatch}
              />
            ) : active.length > 1 ? (
              bulk
            ) : null}
            <div className="list">
              {active.length === 0 && (
                <div className="card empty">
                  <Icon name="queue" />
                  <h2>Queue is empty</h2>
                  {data.files.length > 0 ? (
                    <button onClick={() => setView("Library")}>
                      View library
                    </button>
                  ) : (
                    <p>Start a download to track it here.</p>
                  )}
                </div>
              )}
              {active.map((j) => {
                const paused = j.Status === "paused";
                const canPause = isPausable(j);
                const done = isRetryable(j);
                return (
                  <article className="card tile job" key={j.ID}>
                    {queueBatch.toggle(j.ID, j.Title)}
                    <div className="tile-head">
                      <Thumbnail
                        job={j}
                        file={byFilename.get(j.File)}
                        audio={audioFormats.includes(j.Mode)}
                      />
                      <span className="badge capitalize" data-status={j.Status}>
                        {j.Status}
                      </span>
                    </div>
                    <div className="grow">
                      <CardTitle id={j.ID} title={j.Title}>
                        {Number(j.Mode)
                          ? j.Mode + "p"
                          : j.Mode.replace(":", " · ").toUpperCase()}
                        {(j.Status === "downloading" || paused) && (
                          <>
                            {" "}
                            {j.Size > 0 &&
                              Math.min(
                                100,
                                Math.round((100 * j.Done) / j.Size),
                              ) + "%"}{" "}
                            {j.Speed > 0 && size(j.Speed) + "/s"}{" "}
                            {j.ETA > 0 && duration(j.ETA) + " left"}
                          </>
                        )}
                      </CardTitle>
                      {(j.Status === "downloading" ||
                        j.Status === "processing" ||
                        (paused && j.Size > 0)) && (
                        <progress
                          aria-label="Progress"
                          max={j.Size || 1}
                          value={
                            j.Size && j.Status !== "processing"
                              ? j.Done
                              : undefined
                          }
                        />
                      )}
                      {j.Error && (
                        <small>
                          {j.Error}{" "}
                          <button
                            className="copy-error"
                            onClick={async () => {
                              try {
                                await navigator.clipboard.writeText(j.Error);
                                toast.success("Error copied");
                              } catch {
                                toast.error("Clipboard unavailable.");
                              }
                            }}
                          >
                            Copy error
                          </button>
                        </small>
                      )}
                    </div>
                    <div className="actions">
                      {(canPause || paused) && (
                        <button
                          className={paused ? "resume" : ""}
                          disabled={busy}
                          onClick={() =>
                            act(paused ? "api/resume" : "api/pause", {
                              ID: j.ID,
                            })
                          }
                        >
                          {paused ? "Resume" : "Pause"}
                        </button>
                      )}
                      {done && (
                        <button
                          disabled={busy}
                          onClick={() => act("api/retry", { ID: j.ID })}
                        >
                          Retry
                        </button>
                      )}
                      <button
                        disabled={busy || (!done && !isCancellable(j))}
                        onClick={() =>
                          act(done ? "api/clear" : "api/cancel", { ID: j.ID })
                        }
                      >
                        {done ? "Clear" : "Cancel"}
                      </button>
                    </div>
                  </article>
                );
              })}
            </div>
          </section>
        ) : (
          <section aria-label="Library">
            <BatchActions
              {...batchProps}
              scope="Library"
              rows={files}
              batch={libraryBatch}
            />
            <div className="list">
              {!files.length && (
                <div className="card empty">
                  <img src="./library.svg" alt="" width="152" height="112" />
                  {query || filter !== "All files" ? (
                    <>
                      <h2>No matching files</h2>
                      <button
                        onClick={() => {
                          search("");
                          setFilter("All files");
                        }}
                      >
                        Clear filters
                      </button>
                    </>
                  ) : (
                    <>
                      <h2>
                        {online
                          ? "Your library is empty"
                          : "Connecting to Stash…"}
                      </h2>
                      <p>Finished downloads will appear here.</p>
                    </>
                  )}
                </div>
              )}
              <LibraryCards
                files={files}
                libraryBatch={libraryBatch}
                busy={busy}
                confirmDelete={confirmDelete}
              />
            </div>
          </section>
        )}
        <dialog
          ref={preferencesDialog}
          onClose={() => setSettingsOpen(false)}
          className="preferences"
          aria-labelledby="preferences-title"
        >
          <div className="preferences-heading">
            <h2 id="preferences-title">Settings</h2>
            <button
              aria-label="Close settings"
              onClick={() => preferencesDialog.current?.close()}
            >
              <Icon name="close" />
            </button>
          </div>
          <section aria-labelledby="appearance-heading">
            <h3 id="appearance-heading">
              <Palette size={17} />
              Appearance
            </h3>
            <PreferenceSwitch
              label="Use system theme"
              description="Follow your device’s appearance."
              checked={preferences.systemTheme}
              onChange={(systemTheme) =>
                setPreferences({ ...preferences, systemTheme })
              }
            />
            <PreferenceSwitch
              label="Light mode"
              disabled={preferences.systemTheme}
              description="Use a light background across Stash."
              checked={light}
              onChange={(light) => setPreferences({ ...preferences, light })}
            />
            <PreferenceSwitch
              label="Show landscape"
              description="Display the mountains above the search and link fields."
              checked={preferences.landscape}
              onChange={(landscape) =>
                setPreferences({ ...preferences, landscape })
              }
            />
          </section>
          <section aria-labelledby="downloads-heading">
            <h3 id="downloads-heading">
              <Download size={17} />
              Downloads
            </h3>
            <PreferenceSwitch
              label="Auto start imports and subscriptions"
              description="Applies to URL imports and new subscriptions. Download always starts as soon as a slot opens."
              checked={preferences.autoStart}
              onChange={(autoStart) => {
                setPreferences({ ...preferences, autoStart });
              }}
            />
            <PreferenceSwitch
              label="Show advanced options"
              description="Expand the download settings by default."
              checked={preferences.advanced}
              onChange={(advanced) => {
                setPreferences({ ...preferences, advanced });
                setAdvanced(advanced);
              }}
            />
          </section>
          {settingsOpen && <TelegramSettings />}
          <section aria-labelledby="server-heading">
            <h3 id="server-heading">
              <Server size={17} />
              Server
            </h3>
            <div className="server">
              <span className={online ? "connected" : ""}>
                {online ? "Online" : "Connecting…"}
              </span>
              <span className="disk">
                <Icon name="disk" />
                {online ? size(data.free) + " free" : "—"}
              </span>
            </div>
          </section>
        </dialog>
        <dialog
          ref={alertDialog}
          role="alertdialog"
          aria-labelledby="alert-title"
          aria-describedby="alert-description"
          onClose={(e) => {
            question?.resolve(e.currentTarget.returnValue === "accept");
            e.currentTarget.returnValue = "";
            setQuestion(undefined);
          }}
        >
          <form method="dialog">
            <h2 id="alert-title">{question?.title}</h2>
            <p id="alert-description">{question?.message}</p>
            <div>
              <button value="cancel">Cancel</button>
              <button
                value="accept"
                className={
                  question?.label === "Clear all" ||
                  question?.label === "Remove"
                    ? "remove"
                    : "primary"
                }
              >
                {question?.label}
              </button>
            </div>
          </form>
        </dialog>
        <dialog
          ref={folderDialog}
          className="feed-editor"
          aria-labelledby="folder-title"
          onClose={(e) => {
            e.currentTarget.querySelector("input")?.setCustomValidity("");
            e.currentTarget.querySelector("form")?.reset();
          }}
        >
          <form
            method="dialog"
            onSubmit={(e) => {
              const input = e.currentTarget.querySelector("input")!;
              const Folder = input.value.trim();
              if (
                !Folder ||
                /^[.@]|\.$|^metube(?:\.|$)|[\\/:*?"<>|]/i.test(Folder) ||
                new TextEncoder().encode(Folder).length > 100
              ) {
                e.preventDefault();
                input.setCustomValidity("Enter a short folder name without paths or reserved characters.");
                input.reportValidity();
                return;
              }
              setSettings({ ...downloadSettings, Folder });
            }}
          >
            <h3 id="folder-title">New folder</h3>
            <label>
              Folder name
              <input
                name="folder"
                required
                maxLength={100}
                placeholder="e.g. Concerts"
                onInput={(e) => e.currentTarget.setCustomValidity("")}
              />
            </label>
            <small>Stash creates the folder when it saves the first file.</small>
            <div>
              <button type="button" onClick={() => folderDialog.current?.close()}>
                Cancel
              </button>
              <button className="primary" type="submit">Use folder</button>
            </div>
          </form>
        </dialog>
        <dialog ref={cancelAllDialog} aria-labelledby="cancel-all-title">
          <form method="dialog">
            <h2 id="cancel-all-title">Cancel all unfinished downloads?</h2>
            <p>
              This stops queued, running and paused jobs for everyone and
              removes their partial files. Completed files stay in the library.
            </p>
            <div>
              <button>Keep downloads</button>
              <button
                className="remove"
                disabled={busy || !online || !cancellable.length}
                type="button"
                onClick={() => {
                  cancelAllDialog.current?.close();
                  void act("api/cancel-all", { Confirm: true });
                }}
              >
                Cancel all
              </button>
            </div>
          </form>
        </dialog>
        <dialog ref={dialog} aria-labelledby="delete-title">
          <form method="dialog">
            <h2 id="delete-title">Permanently delete file?</h2>
            {selected && (
              <strong>
                {titleFor(selected)} · {size(selected.Size)}
              </strong>
            )}
            <p>
              This removes the file for everyone, including Samba users. You
              can’t undo this.
            </p>
            <div>
              <button>Cancel</button>
              <button
                className="remove"
                onClick={() => selected && act(fileURL(selected.ID))}
              >
                Delete file
              </button>
            </div>
          </form>
        </dialog>
      </main>
    </>
  );
}
