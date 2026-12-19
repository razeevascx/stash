import { useState, useRef, type ReactNode } from "react";
import { Upload, Trash2 } from "lucide-react";
import { Select } from "./Select";

import type { defaults } from "./downloadSettings";
type Props = {
  value: typeof defaults;
  folders: string[];
  change: (next: typeof defaults) => void;
  password: string;
  setPassword: (next: string) => void;
  media: boolean;
  gallery: boolean;
  playlist: boolean;
  cookies?: boolean;
  updateCookies: (file?: File) => void;
  aria?: boolean;
  busy: boolean;
  subscribe: () => void;
  children: ReactNode;
  bulk: ReactNode;
};
const presets: Record<string, string> = {
  "": "Default",
  compatible: "Prefer H.264 / AAC",
  efficient: "Prefer smaller files",
  quality: "Prefer high quality",
};
export function AdvancedOptions({
  value: v,
  folders,
  change,
  password,
  setPassword,
  media,
  gallery,
  playlist,
  cookies,
  updateCookies,
  aria,
  busy,
  subscribe,
  children,
  bulk,
}: Props) {
  const choices = Array.from(
    new Set([
      "",
      "Videos",
      "Music",
      "Podcasts",
      "Courses",
      "Clips",
      "Images",
      ...folders.filter((f) => !f.startsWith("@")),
    ]),
  );
  const [customFolder, setCustomFolder] = useState(!choices.includes(v.Folder));
  const picker = useRef<HTMLInputElement>(null);
  const update = (patch: Partial<typeof defaults>) =>
    change({ ...v, ...patch });
  const field = (
    key: "Prefix" | "Start" | "End" | "Limit" | "Minutes" | "Filter",
    label: string,
    placeholder: string,
  ) => (
    <label>
      <span className="field-label">{label}</span>
      <input
        value={v[key]}
        type={key === "Limit" || key === "Minutes" ? "number" : "text"}
        min="1"
        placeholder={placeholder}
        onChange={(e) => update({ [key]: e.target.value })}
      />
    </label>
  );
  const check = (
    key: "Sponsor" | "Split" | "SkipMembers" | "Cookies",
    label: string,
  ) => (
    <label className="check-option">
      <input
        type="checkbox"
        checked={v[key]}
        onChange={(e) => update({ [key]: e.target.checked })}
      />
      {label}
    </label>
  );
  return (
    <section className="card advanced-panel" aria-label="Advanced options">
      <section>
        <h3>Output</h3>
        <div className="settings-grid">
          <Select
            showLabel
            label="Download folder"
            value={customFolder ? "/custom" : v.Folder}
            onChange={(Folder) => {
              setCustomFolder(Folder === "/custom");
              update({ Folder: Folder === "/custom" ? "" : Folder });
            }}
            options={[...choices, "/custom"]}
            display={(s) =>
              s === "/custom" ? "Custom folder" : s || "Default"
            }
          />
          {customFolder && (
            <label>
              <span className="field-label">Folder name</span>
              <input
                maxLength={100}
                placeholder="e.g. Concerts"
                value={v.Folder}
                onChange={(e) => update({ Folder: e.target.value })}
              />
            </label>
          )}
          {field("Prefix", "Custom name prefix", "Default")}
          {media && (
            <>
              {field("Start", "Clip start", "e.g. 2:26")}
              {field("End", "Clip end", "e.g. 3:24")}
            </>
          )}
        </div>
        {media && (
          <div className="embed-choices">
            {check("Sponsor", "Remove sponsor segments")}
            {check("Split", "Split by chapters")}
          </div>
        )}
        {media && v.Sponsor && (
          <small>
            SponsorBlock checks video IDs against its public service.
          </small>
        )}
        {media && v.Split && (
          <small>
            Keeps the full download and saves separate files for available
            chapters.
          </small>
        )}
        {media && (v.Start || v.End) && (
          <small>
            Clips use the full download and may start at a nearby keyframe. Turn
            off sponsor removal and chapter splitting when clipping.
          </small>
        )}
      </section>
      <section>
        <h3>Behavior</h3>
        <div className="settings-grid">
          <Select
            showLabel
            label="Auto start imports and subscriptions"
            options={["Yes", "No"]}
            value={v.Paused ? "No" : "Yes"}
            onChange={(s) => update({ Paused: s === "No" })}
          />
          {field("Limit", "Items limit", "Default")}
          {!gallery && (
            <>
              {field("Minutes", "Subscription check (min)", "60")}
              {field("Filter", "Subscription title filter", "Optional regex")}
            </>
          )}
        </div>
        {!gallery && (
          <>
            <div className="subscription-actions">
              {check("SkipMembers", "Skip members-only subscription videos")}
              <button
                disabled={busy || !playlist || !!password}
                onClick={subscribe}
              >
                Subscribe
              </button>
            </div>
            <small>
              {password
                ? "Subscriptions cannot store video passwords."
                : "Subscribe to a playlist to queue future matches. The items limit applies per playlist download or subscription check."}
            </small>
          </>
        )}
      </section>
      <section>
        <h3>{gallery ? "gallery-dl" : "yt-dlp"}</h3>
        <div className="settings-grid">
          {media && (
            <Select
              showLabel
              label="Option presets"
              value={v.Preset}
              options={Object.keys(presets)}
              display={(s) => presets[s]}
              onChange={(Preset) => update({ Preset })}
            />
          )}
          {!gallery && (
            <>
              <label>
                <span className="field-label">Video password</span>
                <input
                  value={password}
                  type="password"
                  autoComplete="off"
                  placeholder="Optional"
                  onChange={(e) => setPassword(e.target.value)}
                />
              </label>
              <Select
                showLabel
                label="Downloader"
                options={aria ? ["", "aria2c"] : [""]}
                value={aria ? v.Downloader : ""}
                display={(s) => s || "Native"}
                onChange={(Downloader) => update({ Downloader })}
              />
            </>
          )}
          {children}
        </div>
        {!gallery && !aria && (
          <small>aria2c is unavailable on this server.</small>
        )}
      </section>
      <section>
        <h3>Tools</h3>
        <div className="tools-grid">
          <div>
            <span className="field-label">Cookies</span>
            <div className="cookie-actions">
              <input
                ref={picker}
                type="file"
                accept=".txt,text/plain"
                hidden
                aria-label="Netscape cookie file"
                onChange={(e) => {
                  const file = e.currentTarget.files?.[0];
                  e.currentTarget.value = "";
                  if (file) updateCookies(file);
                }}
              />
              <button disabled={busy} onClick={() => picker.current?.click()}>
                <Upload size={16} />
                {cookies ? "Replace Cookies" : "Upload Cookies"}
              </button>
              {cookies && (
                <button
                  disabled={busy}
                  aria-label="Remove cookies"
                  title="Remove cookies"
                  onClick={() => updateCookies()}
                >
                  <Trash2 size={16} />
                </button>
              )}
            </div>
            {cookies ? (
              check("Cookies", "Use server cookies")
            ) : (
              <small>No cookies configured</small>
            )}
          </div>
          <div>
            <span className="field-label">Bulk actions</span>
            {bulk}
          </div>
        </div>
      </section>
    </section>
  );
}
