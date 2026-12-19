type QueueRow = { Status?: string };

export function isPausable({ Status }: QueueRow) {
  return Status === "queued" || Status === "downloading";
}

export function isRetryable({ Status }: QueueRow) {
  return Status === "failed" || Status === "cancelled";
}

export function isCancellable(row: QueueRow) {
  return isPausable(row) || row.Status === "paused" ||
    row.Status === "processing" || row.Status === "pausing";
}

export function availableIndices(preview?: { Items?: { Unavailable: boolean }[] } | null) {
  const indices: number[] = [];
  preview?.Items?.forEach((item, index) => {
    if (!item.Unavailable) indices.push(index);
  });
  return indices;
}
