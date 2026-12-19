import { useRef, useState } from "react";
import { Copy, FileInput, FileOutput } from "lucide-react";
import { toast } from "./hangry/components/toast-store";
import { post } from "./post";

type Props = {
  disabled: boolean;
  empty: boolean;
  mode: string;
  options: {
    Limit: number;
    Cookies: boolean;
    Folder: string;
    Prefix: string;
    Paused: boolean;
    Rate: string;
  };
};

export function URLTools({ disabled, empty, mode, options }: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const picker = useRef<HTMLInputElement>(null);
  const controller = useRef<AbortController | null>(null);
  const [text, setText] = useState("");
  const [manual, setManual] = useState(false);
  const [progress, report] = useState("");
  const [errors, setErrors] = useState<string[]>([]);
  const links = [
    ...new Set(
      text
        .split(/\r?\n/)
        .map((s) => s.trim())
        .filter((s) => s && !s.startsWith("#")),
    ),
  ];
  const limit = options.Limit > 0 ? options.Limit : links.length;
  const count = Math.min(limit, links.length);
  function open(value = "", copy = false) {
    setText(value);
    setManual(copy);
    setErrors([]);
    dialog.current?.showModal();
  }
  async function exportURLs(copy: boolean) {
    try {
      const { URLs, Skipped }: { URLs: string[]; Skipped: number } = await (
        await post("api/urls")
      ).json();
      if (!URLs.length) {
        toast.warning("No public queue links to export");
        return;
      }
      const content = URLs.join("\n");
      if (copy) {
        try {
          await navigator.clipboard.writeText(content);
        } catch {
          open(content, true);
          return;
        }
      } else {
        const link = document.createElement("a");
        link.href = URL.createObjectURL(
          new Blob([content + "\n"], { type: "text/plain" }),
        );
        link.download = "stash-queue.txt";
        link.click();
        setTimeout(() => URL.revokeObjectURL(link.href), 30000);
      }
      toast.success(
        (copy ? "Copied " : "Exported ") + URLs.length + " queue links",
        {
          description: Skipped
            ? "Skipped protected or sensitive links."
            : undefined,
        },
      );
    } catch (e) {
      toast.error((e as Error).message);
    }
  }
  async function importURLs() {
    const abort = new AbortController();
    controller.current = abort;
    const failures: string[] = [];
    let added = 0;
    setErrors([]);
    for (const [i, URL] of links.slice(0, count).entries()) {
      if (abort.signal.aborted) break;
      report("Checking " + (i + 1) + " of " + count);
      try {
        const p = await (
          await post(
            "api/inspect",
            { URL, Mode: mode, Options: { Cookies: options.Cookies } },
            abort.signal,
          )
        ).json();
        if (p.Playlist) {
          const Indices = p.Items.flatMap(
            (item: { Unavailable: boolean }, index: number) =>
              item.Unavailable ? [] : [index],
          );
          const response = await post(
            "api/playlist",
            {
              ID: p.Playlist,
              Indices,
              Mode: p.Gallery
                ? "gallery"
                : mode.endsWith(":")
                  ? mode + "en"
                  : mode,
              Options:
                p.Gallery && mode !== "gallery"
                  ? {
                      Cookies: options.Cookies,
                      Folder: options.Folder,
                      Prefix: options.Prefix,
                      Paused: options.Paused,
                      Rate: options.Rate,
                    }
                  : options,
            },
            abort.signal,
          );
          added += (await response.json()).Added;
          continue;
        }
        const Mode = mode.endsWith(":")
          ? mode + (p.Captions?.[0]?.Code ?? "")
          : mode;
        await post("api/add", { URL, Mode, Options: options }, abort.signal);
        added++;
      } catch (e) {
        if (abort.signal.aborted) break;
        const message = (e as Error).message;
        failures.push(
          "Link " +
            (i + 1) +
            " · " +
            (message.startsWith("Already downloaded")
              ? "Already downloaded."
              : message),
        );
      }
    }
    controller.current = null;
    report("");
    setErrors(failures);
    if (!failures.length) dialog.current?.close();
    toast.info(
      (abort.signal.aborted ? "Stopped. " : "") +
        "Queued " +
        added +
        (added === 1 ? " download" : " downloads"),
    );
  }
  return (
    <div className="url-tools">
      <button disabled={disabled} onClick={() => open()}>
        <FileInput size={16} />
        Import URLs
      </button>
      <button disabled={disabled || empty} onClick={() => exportURLs(false)}>
        <FileOutput size={16} />
        Export URLs
      </button>
      <button disabled={disabled || empty} onClick={() => exportURLs(true)}>
        <Copy size={16} />
        Copy URLs
      </button>
      <dialog
        className="url-dialog"
        ref={dialog}
        aria-label={manual ? "Copy URLs" : "Import URLs"}
        onCancel={(e) => {
          if (progress) {
            e.preventDefault();
            controller.current?.abort();
          }
        }}
        onClose={() => setText("")}
      >
        <h2>{manual ? "Copy URLs" : "Import URLs"}</h2>
        {!manual && (
          <>
            <p>
              Paste one link per line, or load a text file. Collections include
              all available items. Uses the current download settings. Passwords
              are excluded.
            </p>
            <input
              ref={picker}
              hidden
              type="file"
              accept=".txt,text/plain"
              onChange={async (e) => {
                const file = e.target.files?.[0];
                e.target.value = "";
                if (!file) return;
                if (file.size > 1048576) {
                  setErrors(["Choose a text file under 1 MB."]);
                  return;
                }
                try {
                  setText(await file.text());
                  setErrors([]);
                } catch {
                  setErrors(["Could not read this file."]);
                }
              }}
            />
            <button
              disabled={!!progress}
              onClick={() => picker.current?.click()}
            >
              Choose text file
            </button>
          </>
        )}
        <textarea
          aria-label="URLs"
          spellCheck={false}
          placeholder="https://…"
          value={text}
          readOnly={manual || !!progress}
          onFocus={(e) => {
            if (manual) e.target.select();
          }}
          onChange={(e) => {
            setText(e.target.value);
            setErrors([]);
          }}
        />
        {!manual && (
          <small role="status">
            {progress ||
              count + " of " + links.length + " unique links selected"}
          </small>
        )}
        {errors.length > 0 && (
          <ul role="alert">
            {errors.map((s) => (
              <li key={s}>{s}</li>
            ))}
          </ul>
        )}
        <footer>
          <button
            onClick={() =>
              progress ? controller.current?.abort() : dialog.current?.close()
            }
          >
            {progress ? "Stop" : manual ? "Done" : "Close"}
          </button>
          {!manual && (
            <button
              className="primary"
              disabled={!!progress || !count || disabled}
              onClick={importURLs}
            >
              Import URLs
            </button>
          )}
        </footer>
      </dialog>
    </div>
  );
}
