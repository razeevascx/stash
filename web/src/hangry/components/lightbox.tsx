// Adapted from Hangry UI https://ui.razeev.com/r/lightbox.json
// Custom triggers and lazy media content extend the original image lightbox.

import {
  memo,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
  type ComponentProps,
} from "react";
import * as motion from "motion/react-client";
import { useReducedMotion } from "motion/react";
import { X } from "lucide-react";
import { cn } from "cn";

interface LightboxProps extends Omit<
  ComponentProps<"button">,
  "children" | "onClick" | "type"
> {
  src: string;
  trigger?: ReactNode;
  children?: ReactNode;
  compact?: boolean;
  alt: string;
  caption?: string;
  triggerLabel?: string;
  thumbnailClassName?: string;
}

export const Lightbox = memo(function Lightbox({
  src,
  trigger,
  children,
  compact,
  alt,
  caption,
  triggerLabel = "View image",
  thumbnailClassName = "size-12 rounded-md object-cover",
  className = "",
  ...props
}: LightboxProps) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        {...props}
        type="button"
        aria-haspopup="dialog"
        aria-label={`${triggerLabel} ${alt}`}
        onClick={() => setOpen(true)}
        className={cn(
          !trigger &&
            "mx-auto flex w-fit items-center gap-3 rounded-lg border border-border bg-background py-1.5 pr-4 pl-1.5 text-sm font-medium text-foreground transition-colors hover:bg-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
          className,
        )}
      >
        {trigger ?? (
          <>
            <img
              src={src}
              alt=""
              loading="lazy"
              className={thumbnailClassName}
            />
            {triggerLabel}
          </>
        )}
      </button>

      {open && (
        <LightboxDialog
          src={src}
          alt={alt}
          caption={caption}
          compact={compact}
          onDismiss={() => setOpen(false)}
        >
          {children}
        </LightboxDialog>
      )}
    </>
  );
});

function LightboxDialog({
  src, alt, caption, compact, children, onDismiss,
}: Pick<LightboxProps, "src" | "alt" | "caption" | "compact" | "children"> & {
  onDismiss: () => void;
}) {
  const [zoomWidth, setZoomWidth] = useState(0);
  const viewport = useRef<HTMLDivElement>(null);
  const image = useRef<HTMLImageElement>(null);
  function toggleZoom() {
    setZoomWidth(zoomWidth ? 0 : (image.current?.clientWidth ?? 0) * 2);
  }
  useLayoutEffect(() => {
    const pane = viewport.current;
    if (!pane) return;
    pane.scrollLeft = (pane.scrollWidth - pane.clientWidth) / 2;
    pane.scrollTop = (pane.scrollHeight - pane.clientHeight) / 2;
  }, [zoomWidth]);
  const dialogRef = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    dialogRef.current?.showModal();
  }, []);
  const reducedMotion = useReducedMotion();
  const captionId = useId();

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog || "closedBy" in HTMLDialogElement.prototype) return;

    let pressedOutside = false;
    const isOutside = (event: PointerEvent) => {
      const bounds = dialog.getBoundingClientRect();
      return (
        event.clientX < bounds.left ||
        event.clientX > bounds.right ||
        event.clientY < bounds.top ||
        event.clientY > bounds.bottom
      );
    };
    const handlePointerDown = (event: PointerEvent) => {
      pressedOutside = isOutside(event);
    };
    const handlePointerUp = (event: PointerEvent) => {
      if (pressedOutside && isOutside(event)) dialog.close();
      pressedOutside = false;
    };

    dialog.addEventListener("pointerdown", handlePointerDown);
    dialog.addEventListener("pointerup", handlePointerUp);
    return () => {
      dialog.removeEventListener("pointerdown", handlePointerDown);
      dialog.removeEventListener("pointerup", handlePointerUp);
    };
  }, []);

  return (
    <dialog
      ref={dialogRef}
      aria-label={caption ?? alt}
      aria-describedby={caption ? captionId : undefined}
      {...({ closedby: "any" } as { closedby: "any" })}
      onClose={onDismiss}
      className={cn("lightbox", compact && "lightbox-compact")}
    >
      <button
        type="button"
        aria-label={children ? "Close player" : "Close image"}
        onClick={() => dialogRef.current?.close()}
        className="lightbox-close"
      >
        <X aria-hidden="true" className="size-5" />
      </button>
      <motion.div
        initial={reducedMotion ? false : { opacity: 0, y: 12, scale: 0.98 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        transition={{ duration: reducedMotion ? 0 : 0.22, ease: "easeOut" }}
        className="lightbox-body"
      >
        {children ?? (
          <div ref={viewport} className="lightbox-viewport">
            <button
              type="button"
              aria-label={zoomWidth ? "Reset image zoom" : "Zoom image"}
              title="Double-click to zoom or reset"
              onDoubleClick={toggleZoom}
              onKeyDown={(event) => {
                if (event.key !== "Enter" && event.key !== " ") return;
                event.preventDefault();
                toggleZoom();
              }}
              data-zoomed={!!zoomWidth}
              style={zoomWidth ? { width: zoomWidth } : undefined}
            >
              <img ref={image} src={src} alt={alt} />
            </button>
          </div>
        )}
        {caption ? (
          <p id={captionId} className="lightbox-caption">
            {caption}
          </p>
        ) : null}
      </motion.div>
    </dialog>
  );
}
