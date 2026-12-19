// Adapted from Hangry UI https://ui.razeev.com/r/lightbox.json
// Custom triggers and lazy media content extend the original image lightbox.

import {
  memo,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
  type ComponentProps,
} from "react";
import * as motion from "motion/react-client";
import { useReducedMotion } from "motion/react";
import { X } from "lucide-react";

interface LightboxProps extends Omit<
  ComponentProps<"button">,
  "children" | "onClick" | "type"
> {
  trigger: ReactNode;
  children: ReactNode;
  alt: string;
  triggerLabel?: string;
}

export const Lightbox = memo(function Lightbox({
  trigger,
  children,
  alt,
  triggerLabel = "View image",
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
        className={className}
      >
        {trigger}
      </button>

      {open && (
        <LightboxDialog
          alt={alt}
          onDismiss={() => setOpen(false)}
        >
          {children}
        </LightboxDialog>
      )}
    </>
  );
});

function LightboxDialog({
  alt, children, onDismiss,
}: Pick<LightboxProps, "alt" | "children"> & {
  onDismiss: () => void;
}) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    dialogRef.current?.showModal();
  }, []);
  const reducedMotion = useReducedMotion();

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
      aria-label={alt}
      {...({ closedby: "any" } as { closedby: "any" })}
      onClose={onDismiss}
      className="lightbox"
    >
      <button
        type="button"
        aria-label="Close player"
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
        {children}
      </motion.div>
    </dialog>
  );
}
