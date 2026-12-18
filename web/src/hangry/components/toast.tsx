// Adapted from Hangry UI https://ui.razeev.com/r/toast.json

import {
  memo,
  useCallback,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from "react";
import * as motion from "motion/react-client";
import { AnimatePresence, useReducedMotion } from "motion/react";
import { CircleCheck, CircleX, Info, TriangleAlert, X } from "lucide-react";

import { toast, toastStore, type ToastVariant } from "./toast-store";

export type { ToastOptions, ToastVariant } from "./toast-store";

interface ToastProps {
  message?: string;
  description?: string;
  variant?: ToastVariant;
  duration?: number;
  paused?: boolean;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  action?: ReactNode;
  className?: string;
}

const statuses = {
  neutral: { icon: Info },
  info: { icon: Info },
  success: { icon: CircleCheck },
  warning: { icon: TriangleAlert },
  error: { icon: CircleX },
};

export const Toast = memo(function Toast({
  message = "Your changes have been saved.",
  description,
  variant = "success",
  duration = 5000,
  paused: pauseTimer = false,
  open,
  onOpenChange,
  action,
  className = "",
}: ToastProps = {}) {
  const { setInteracting, isOpen, reducedMotion, Icon, dismiss } =
    useToastTimer({
      open,
      paused: pauseTimer,
      duration,
      message,
      onOpenChange,
      variant,
    });
  return (
    <AnimatePresence initial={false}>
      {isOpen ? (
        <motion.div
          {...toastMotion(reducedMotion)}
          onPointerEnter={() => setInteracting(true)}
          onPointerLeave={(event) => {
            if (!event.currentTarget.contains(document.activeElement))
              setInteracting(false);
          }}
          onFocusCapture={() => setInteracting(true)}
          onBlurCapture={(event) => {
            if (
              !event.currentTarget.contains(event.relatedTarget) &&
              !event.currentTarget.matches(":hover")
            )
              setInteracting(false);
          }}
          onKeyDown={(event) => {
            if (event.key === "Escape") {
              event.stopPropagation();
              dismiss();
            }
          }}
          className={`w-full max-w-sm ${className}`}
        >
          <div className="card notification" data-variant={variant}>
            <div className="flex items-start gap-3">
              <Icon aria-hidden="true" className="mt-0.5 size-5 shrink-0" />
              <output
                className="min-w-0 flex-1"
                aria-live={variant === "error" ? "assertive" : "polite"}
                aria-atomic="true"
              >
                <p className="text-base/6 font-medium text-foreground">
                  {message}
                </p>
                {description ? (
                  <p className="mt-1 typography-body">{description}</p>
                ) : null}
              </output>
              <button
                type="button"
                aria-label="Dismiss notification"
                onClick={dismiss}
                className="-mt-1 -mr-1 size-9 min-h-0! shrink-0 p-0!"
              >
                <X aria-hidden="true" className="size-4" />
              </button>
            </div>
            {action ? <div className="mt-3 pl-8">{action}</div> : null}
          </div>
        </motion.div>
      ) : null}
    </AnimatePresence>
  );
});

function subscribeVisibility(listener: () => void) {
  document.addEventListener("visibilitychange", listener);
  return () => document.removeEventListener("visibilitychange", listener);
}

const getDocumentHidden = () => document.hidden;
const getServerHidden = () => false;

export const Toaster = memo(function Toaster() {
  const notifications = useSyncExternalStore(
    toastStore.subscribe,
    toastStore.getSnapshot,
    toastStore.getServerSnapshot,
  );
  const documentHidden = useSyncExternalStore(
    subscribeVisibility,
    getDocumentHidden,
    getServerHidden,
  );
  const [expanded, setExpanded] = useState(false);
  const reducedMotion = useReducedMotion();

  // A new batch must not inherit the previous stack's interaction state.
  if (!notifications.length && expanded) setExpanded(false);

  return (
    <section
      aria-label="Notifications"
      className="pointer-events-none fixed inset-x-4 bottom-4 z-100 mx-auto w-auto max-w-sm sm:left-auto sm:mx-0 sm:w-96"
    >
      <div
        onPointerEnter={() => setExpanded(true)}
        onPointerLeave={(event) => {
          if (!event.currentTarget.contains(document.activeElement))
            setExpanded(false);
        }}
        onFocusCapture={() => setExpanded(true)}
        onBlurCapture={(event) => {
          if (
            !event.currentTarget.contains(event.relatedTarget) &&
            !event.currentTarget.matches(":hover")
          )
            setExpanded(false);
        }}
        className="relative grid items-end gap-3"
      >
        <AnimatePresence initial={false} mode="popLayout">
          {notifications.map((notification, depth) => (
            <motion.div
              key={notification.id}
              layout={!reducedMotion}
              initial={reducedMotion ? false : { opacity: 0, y: 20 }}
              animate={{
                opacity: 1,
                y: expanded ? 0 : -depth * 14,
                scale: expanded ? 1 : 1 - depth * 0.05,
              }}
              exit={{
                opacity: 0,
                y: reducedMotion ? 0 : 8,
                transition: {
                  duration: reducedMotion ? 0 : 0.2,
                  ease: "easeOut",
                },
              }}
              transition={
                reducedMotion
                  ? { duration: 0 }
                  : {
                      type: "spring",
                      stiffness: 280,
                      damping: 30,
                      opacity: { duration: 0.2 },
                    }
              }
              inert={!expanded && depth > 0}
              style={{
                zIndex: 3 - depth,
                order: -depth,
                transformOrigin: "center bottom",
              }}
              className={[
                "pointer-events-auto min-h-0 min-w-0",
                expanded ? "[grid-area:auto]" : "[grid-area:1/1]",
                !expanded &&
                  depth > 0 &&
                  "h-full overflow-hidden contain-[size]",
              ]
                .filter(Boolean)
                .join(" ")}
            >
              <Toast
                {...notification}
                open
                variant={notification.variant ?? "neutral"}
                description={notification.description ?? ""}
                paused={expanded || documentHidden}
                className="h-full"
                onOpenChange={(open) => {
                  if (!open) toast.dismiss(notification.id);
                }}
              />
            </motion.div>
          ))}
        </AnimatePresence>
      </div>
    </section>
  );
});

function useToastTimer({
  open,
  paused: pauseTimer = false,
  duration = 5000,
  message,
  onOpenChange,
  variant = "success",
}: ToastProps) {
  const [visible, setVisible] = useState(true);
  const [interacting, setInteracting] = useState(false);
  const paused = pauseTimer || interacting;
  const isOpen = open ?? visible;
  const remaining = useRef(duration);
  const reducedMotion = useReducedMotion();
  const { icon: Icon } = statuses[variant];
  const dismiss = useCallback(() => {
    setVisible(false);
    onOpenChange?.(false);
  }, [onOpenChange]);

  useEffect(() => {
    remaining.current = duration;
  }, [duration, isOpen, message]);
  useEffect(() => {
    if (!isOpen || paused || duration <= 0) return;
    const started = Date.now();
    const timer = window.setTimeout(dismiss, Math.max(0, remaining.current));
    return () => {
      window.clearTimeout(timer);
      remaining.current = Math.max(
        0,
        remaining.current - (Date.now() - started),
      );
    };
  }, [isOpen, paused, duration, message, dismiss]);

  return { setInteracting, isOpen, reducedMotion, Icon, dismiss };
}

function toastMotion(reduced: boolean | null) {
  const hidden = { opacity: 0, y: reduced ? 0 : 12, scale: reduced ? 1 : 0.98 };
  return {
    initial: reduced ? (false as const) : { ...hidden, y: 16 },
    animate: { opacity: 1, y: 0, scale: 1 },
    exit: hidden,
    transition: { duration: reduced ? 0 : 0.2, ease: "easeOut" as const },
  };
}
