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
