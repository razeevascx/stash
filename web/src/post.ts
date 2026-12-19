export async function post(
  path: string,
  body: object = {},
  signal?: AbortSignal,
) {
  const file = body instanceof File;
  const res = await fetch(path, {
    method: "POST",
    headers: {
      "X-Stash": "1",
      "Content-Type": file ? "text/plain" : "application/json",
    },
    body: file ? body : JSON.stringify(body),
    signal,
  });
  if (!res.ok) throw Error((await res.text()).trim() || "Request failed.");
  return res;
}

export async function postBatch(op: string, targets: { ID: string }[]) {
  const failed = new Set<string>();
  const remaining = targets.values();
  let reason = "";
  async function worker() {
    for (const { ID } of remaining) {
      try {
        await post("api/" + op, { ID });
      } catch (error) {
        failed.add(ID);
        reason ||= (error as Error).message;
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(4, targets.length) }, worker));
  return { failed, reason };
}
