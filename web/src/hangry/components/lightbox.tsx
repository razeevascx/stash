// Adapted from Hangry UI https://ui.razeev.com/r/lightbox.json
// Custom triggers and lazy media content extend the original image lightbox.

import {
  memo,
  useEffect,
  useId,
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
  const [zoom, setZoom] = useState(1);
  const dialogRef = useRef<HTMLDialogElement>(null);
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
    <>
      <button
        {...props}
        type="button"
        aria-haspopup="dialog"
        aria-label={`${triggerLabel} ${alt}`}
        onClick={() => {
          setZoom(1);
          dialogRef.current?.showModal();
          setOpen(true);
        }}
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

      <dialog
        ref={dialogRef}
        aria-label={caption ?? alt}
        aria-describedby={caption ? captionId : undefined}
        {...({ closedby: "any" } as { closedby: "any" })}
        onClose={() => setOpen(false)}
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
          animate={
            open || reducedMotion
              ? { opacity: 1, y: 0, scale: 1 }
              : { opacity: 0, y: 12, scale: 0.98 }
          }
          transition={{ duration: reducedMotion ? 0 : 0.22, ease: "easeOut" }}
          className="lightbox-body"
        >
          {children ? (
            open ? (
              children
            ) : null
          ) : (
            <div className="flex max-h-[calc(90dvh-3rem)] min-h-0 w-full flex-1 scrollbar-none items-center justify-center overflow-auto [&::-webkit-scrollbar]:hidden">
              <button
                type="button"
                aria-label={zoom > 1 ? "Reset image zoom" : "Zoom image"}
                title="Double-click to zoom or reset"
                onDoubleClick={() => setZoom((value) => (value > 1 ? 1 : 2))}
                onKeyDown={(event) => {
                  if (event.key !== "Enter" && event.key !== " ") return;
                  event.preventDefault();
                  setZoom((value) => (value > 1 ? 1 : 2));
                }}
                data-zoomed={zoom > 1}
                className="block cursor-zoom-in rounded-lg border-0 bg-transparent p-0 focus-visible:outline-2 focus-visible:outline-ring data-[zoomed=true]:cursor-zoom-out"
              >
                <img
                  src={src}
                  alt={alt}
                  className="h-auto max-h-[calc(90dvh-3rem)] max-w-full origin-center rounded-lg object-contain"
                  style={{
                    transform: `scale(${zoom})`,
                    transition: reducedMotion
                      ? "none"
                      : "transform 180ms ease-out",
                  }}
                />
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
    </>
  );
});
