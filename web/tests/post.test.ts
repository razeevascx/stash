import { expect, test } from "bun:test";
import { postBatch } from "../src/post";

test("bulk requests are bounded and retain only failed IDs", async () => {
  const original = globalThis.fetch;
  const seen: string[] = [];
  let active = 0;
  let peak = 0;
  try {
    globalThis.fetch = (async (_: RequestInfo, init: RequestInit) => {
      const { ID } = JSON.parse(String(init.body));
      seen.push(ID);
      peak = Math.max(peak, ++active);
      await Bun.sleep(2);
      active--;
      return ID === "2" || ID === "6"
        ? new Response("Queue changed", { status: 409 })
        : new Response();
    }) as typeof fetch;
    const rows = Array.from({ length: 9 }, (_, i) => ({ ID: String(i) }));
    const { failed, reason } = await postBatch("retry", rows);
    expect(peak).toBe(4);
    expect(seen).toEqual(rows.map((r) => r.ID));
    expect(failed).toEqual(new Set(["2", "6"]));
    expect(reason).toBe("Queue changed");
  } finally {
    globalThis.fetch = original;
  }
});
