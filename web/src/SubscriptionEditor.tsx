import { useRef, useState } from "react";
import type { Subscription } from "./downloadSettings";
import { post } from "./post";
import { toast } from "./hangry/components/toast-store";

export function SubscriptionEditor({
  feed,
  disabled,
}: {
  feed: Subscription;
  disabled: boolean;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [message, setMessage] = useState("");
  const [saving, setSaving] = useState(false);
  return (
    <>
      <button
        disabled={disabled}
        onClick={() => {
          setMessage("");
          dialog.current?.querySelector("form")?.reset();
          dialog.current?.showModal();
        }}
      >
        Edit
      </button>
      <dialog
        ref={dialog}
        className="feed-editor"
        aria-label="Edit subscription"
      >
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            const fields = new FormData(e.currentTarget);
            setSaving(true);
            try {
              await post("api/update-subscription", {
                ID: feed.ID,
                Title: String(fields.get("title")).trim(),
                Options: { Folder: String(fields.get("folder")).trim() },
                Subscription: {
                  Minutes: Number(fields.get("minutes")),
                  Filter: fields.get("filter"),
                  SkipMembers: fields.has("skip"),
                  Disabled: !fields.has("enabled"),
                },
              });
              dialog.current?.close();
              toast.success("Subscription updated");
            } catch (error) {
              setMessage((error as Error).message);
            } finally {
              setSaving(false);
            }
          }}
        >
          <h2>Edit subscription</h2>
          <label>
            Name
            <input name="title" required defaultValue={feed.Title} />
          </label>
          <label>
            Download folder
            <input
              name="folder"
              placeholder="Default"
              defaultValue={feed.Folder}
            />
          </label>
          <label>
            Check interval (minutes)
            <input
              name="minutes"
              type="number"
              min={1}
              max={43200}
              required
              defaultValue={feed.Minutes}
            />
          </label>
          <label>
            Title filter
            <input
              name="filter"
              placeholder="Optional regex"
              defaultValue={feed.Filter}
            />
          </label>
          <label className="row">
            Skip members-only videos
            <input
              role="switch"
              type="checkbox"
              name="skip"
              defaultChecked={feed.SkipMembers}
            />
          </label>
          <label className="row">
            Enabled
            <input
              role="switch"
              type="checkbox"
              name="enabled"
              defaultChecked={!feed.Disabled}
            />
          </label>
          {message && <small role="alert">{message}</small>}
          <footer>
            <button type="button" onClick={() => dialog.current?.close()}>
              Cancel
            </button>
            <button disabled={saving} className="primary">
              Save
            </button>
          </footer>
        </form>
      </dialog>
    </>
  );
}
