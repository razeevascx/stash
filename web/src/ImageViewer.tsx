import { useEffect, useLayoutEffect, useRef, useState } from "react";

type Props = {
  src: string;
  title: string;
};

export function ImageViewer({ src, title }: Props) {
  const [zoom, setZoom] = useState(1);
  const pane = useRef<HTMLDivElement>(null);
  const photo = useRef<HTMLImageElement>(null);
  const drag = useRef<{ x: number; y: number } | null>(null);

  // Size the scrollable image itself, keeping every edge inside the scroll range.
  useLayoutEffect(() => {
    const box = pane.current!;
    const image = photo.current!;
    const fit = () => {
      if (!image.naturalWidth || !box.clientWidth || !box.clientHeight) return;
      box.style.setProperty(
        "--photo-ratio",
        image.naturalWidth + " / " + image.naturalHeight,
      );
      const scale =
        Math.min(
          box.clientWidth / image.naturalWidth,
          box.clientHeight / image.naturalHeight,
        ) * zoom;
      image.style.width = Math.floor(image.naturalWidth * scale) + "px";
      image.style.height = Math.floor(image.naturalHeight * scale) + "px";
      box.scrollLeft = (box.scrollWidth - box.clientWidth) / 2;
      box.scrollTop = (box.scrollHeight - box.clientHeight) / 2;
    };
    const observer = new ResizeObserver(fit);
    observer.observe(box);
    image.addEventListener("load", fit);
    fit();
    return () => {
      observer.disconnect();
      image.removeEventListener("load", fit);
    };
  }, [src, zoom]);

  useEffect(() => {
    pane.current?.focus({ preventScroll: true });
  }, []);

  function changeZoom(step: number) {
    setZoom((z) => Math.max(1, Math.min(4, z + step)));
  }
  return (
    <div
      className="media-player image-player"
      onKeyDown={(e) => {
        if (e.ctrlKey || e.metaKey || e.altKey) return;
        if (e.key === "+" || e.key === "=") changeZoom(0.5);
        else if (e.key === "-") changeZoom(-0.5);
        else if (e.key === "0") setZoom(1);
        else return;
        e.preventDefault();
      }}
    >
      <div
        className="image-pane"
        ref={pane}
        data-zoomed={zoom > 1}
        tabIndex={0}
        role="region"
        aria-label={title}
        onDoubleClick={() => setZoom(zoom === 1 ? 2 : 1)}
        onPointerDown={(e) => {
          if (zoom === 1 || e.pointerType === "touch" || e.button !== 0) return;
          const el = e.currentTarget;
          drag.current = {
            x: e.clientX + el.scrollLeft,
            y: e.clientY + el.scrollTop,
          };
          el.setPointerCapture(e.pointerId);
        }}
        onPointerMove={(e) => {
          if (!drag.current || !e.currentTarget.hasPointerCapture(e.pointerId))
            return;
          e.currentTarget.scrollTo(
            drag.current.x - e.clientX,
            drag.current.y - e.clientY,
          );
        }}
        onLostPointerCapture={() => {
          drag.current = null;
        }}
      >
        <img key={src} ref={photo} src={src} alt={title} draggable={false} />
      </div>
    </div>
  );
}
