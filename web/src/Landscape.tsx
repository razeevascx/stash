import { useEffect, useRef } from "react";

// Draw once at low resolution so the ridges keep their pixel edges at any scale.
export function Landscape({ lightMode }: { lightMode: boolean }) {
  const ref = useRef<HTMLCanvasElement>(null);
  useEffect(() => {
    const ctx = ref.current?.getContext("2d");
    if (!ctx) return;
    let seed = 42;
    const random = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
    const dot = (x: number, y: number, color: string) => {
      ctx.fillStyle = color;
      ctx.fillRect(x, y, 1, 1);
    };
    const ink = lightMode ? "#f8f7f5" : "#101011";
    for (let x = 0; x < 336; x++) {
      for (let y = 0; y < 90; y++) {
        const distance = Math.hypot(x - 224, y - 44);
        if (distance < 31) {
          dot(x, y, y < 29 ? "#ff914e" : y < 43 ? "#ff753b" : "#ef5425");
          if (y > 40 && y % 4 === 0) dot(x, y, ink);
        } else if (random() < 0.004) dot(x, y, "#d48a60");
      }
    }
    for (const [x, y] of [
      [121, 31],
      [270, 14],
      [180, 12],
      [56, 52],
    ]) {
      for (let d = -2; d <= 2; d++) {
        dot(x + d, y, "#ffb581");
        dot(x, y + d, "#ffb581");
      }
    }
    const ridges = [
      [85, 77, 70, 57, 65, 43, 54, 34, 43, 59, 47, 52, 35, 48, 53, 57, 74, 83],
      [89, 86, 72, 80, 68, 59, 67, 53, 30, 51, 66, 57, 65, 43, 32, 55, 66, 80],
      [90, 88, 84, 79, 65, 74, 62, 72, 59, 72, 78, 69, 56, 61, 52, 46, 63, 77],
      [92, 89, 87, 85, 79, 76, 80, 75, 71, 79, 85, 80, 78, 70, 65, 58, 67, 72],
    ];
    ridges.forEach((points, layer) => {
      const shade = (
        lightMode
          ? ["#f8ba8c", "#f08750", "#c7512a", "#763324"]
          : ["#873b25", "#c54d26", "#87351e", "#41211a"]
      )[layer];
      for (let x = 0; x < 336; x++) {
        const i = Math.floor(x / 20);
        const slope = (points[i + 1] - points[i]) / 20;
        const top = Math.floor(
          points[i] + (x % 20) * slope + Math.sin(x * 0.57) + random() * 2,
        );
        for (let y = top; y < 90; y++) {
          const depth = y - top;
          const light = (x < 224 ? slope : -slope) > 0;
          const pattern =
            Math.sin(x * 0.52 + y * 0.35) + Math.sin(x * 0.95 - y * 0.6);
          const density =
            (light ? 0.85 : 0.32) + pattern * 0.15 - depth * 0.036;
          const threshold = (x + y) % 2 === 0 ? 0.2 : 0.63;
          dot(
            x,
            y,
            density + random() * 0.26 > threshold
              ? depth < 2 && light && layer < 3
                ? "#ff8747"
                : shade
              : ink,
          );
        }
      }
    });
  }, [lightMode]);
  return (
    <canvas
      ref={ref}
      width="336"
      height="90"
      className="landscape"
      aria-hidden="true"
    />
  );
}
