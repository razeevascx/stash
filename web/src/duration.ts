export function duration(n: number) {
  return [
    Math.floor(n / 3600) || null,
    Math.floor(n / 60) % 60,
    Math.floor(n % 60),
  ]
    .filter((v) => v !== null)
    .map((v) => String(v).padStart(2, "0"))
    .join(":");
}
