import { fileURL } from "./library";
import { isCancellable, isPausable, isRetryable } from "./queue";
import { Download, X } from "lucide-react";
import type { useBatch } from "./useBatch";
import { useState } from "react";
import { post } from "./post";
import { toast } from "./hangry/components/toast-store";

type Row = { ID: string; Title: string; Status?: string; Disabled?: boolean };
type Props = {
  rows: Row[];
  scope: "Queue" | "Library" | "Subscriptions";
  batch: ReturnType<typeof useBatch>;
  ask: (title: string, message: string, action: string) => Promise<boolean>;
  disabled: boolean;
};
export function BatchActions({
  scope,
  rows,
  batch: { ids, setIds },
  ask,
  disabled,
}: Props) {
  const [working, setWorking] = useState(false);
  const selected = ids ? rows.filter((r) => ids.has(r.ID)) : [];
  const all = rows.length === selected.length;
  const feeds = scope === "Subscriptions";
  const queue = scope === "Queue";
  function action(label: string, op: string, targets = selected, warning = "") {
    if (!targets.length) return null;
    return (
      <button
        disabled={disabled || working}
        onClick={async () => {
          if (
            warning &&
            !(await ask(label + " (" + targets.length + ")?", warning, label))
          )
            return;
          setWorking(true);
          let success = 0,
            error = "";
          for (const { ID } of targets) {
            try {
              await post("api/" + op, { ID });
              success++;
            } catch (e) {
              error ||= (e as Error).message;
            }
          }
          const summary = success + " of " + targets.length + " updated";
          if (error) toast.warning(summary, { description: error });
          else toast.success(summary);
          setWorking(false);
          setIds(undefined);
        }}
      >
        {label}
      </button>
    );
  }
  if ((!rows.length || (rows.length === 1 && queue)) && !ids) return null;
  const checkable = feeds
    ? (ids ? selected : rows).filter((r) => !r.Disabled)
    : [];
  const retryable = queue ? selected.filter(isRetryable) : [];
  return (
    <div className="batch-actions">
      {ids && (
        <>
          <span role="status">{selected.length} selected</span>
          {!all && (
            <button
              disabled={working}
              onClick={() => setIds(new Set(rows.map((r) => r.ID)))}
            >
              Select all
            </button>
          )}
          {queue && (
            <>
              {action("Pause", "pause", selected.filter(isPausable))}
              {action(
                "Resume",
                "resume",
                selected.filter((r) => r.Status === "paused"),
              )}
              {action(
                "Cancel downloads",
                "cancel",
                selected.filter(isCancellable),
                "Stop the selected downloads for everyone.",
              )}
              {action("Retry", "retry", retryable)}
              {action(
                "Clear",
                "clear",
                retryable,
                "Remove the selected queue entries.",
              )}
            </>
          )}
          {feeds &&
            action(
              "Unsubscribe",
              "unsubscribe",
              selected,
              "Stop checking these feeds. Saved files stay in the Library.",
            )}
          {scope === "Library" && selected.length > 0 && (
            <button
              onClick={() => {
                for (const row of selected) {
                  const a = document.createElement("a");
                  a.href = fileURL(row.ID, true);
                  a.download = "";
                  a.click();
                }
                setIds(undefined);
              }}
            >
              <Download size={16} /> Download
            </button>
          )}
        </>
      )}
      {feeds &&
        action(
          ids ? "Check selected" : "Check all",
          "check-subscription",
          checkable,
        )}
      <button
        disabled={working}
        className={ids ? "exit-selection" : undefined}
        aria-label={ids ? "Exit selection" : undefined}
        title={ids ? "Exit selection" : undefined}
        onClick={() => setIds(ids ? undefined : new Set())}
      >
        {ids ? <X size={18} /> : "Select items"}
      </button>
    </div>
  );
}
