import { useEffect, useId, useRef, useState, type ReactNode } from "react";

type Props = {
  label: string;
  showLabel?: boolean;
  icon?: ReactNode;
  options: string[];
  value: string;
  onChange: (value: string) => void;
  display?: (value: string) => string;
};

export function Select({
  label,
  showLabel,
  icon,
  options,
  value,
  onChange,
  display = String,
}: Props) {
  const id = useId();
  const root = useRef<HTMLDivElement>(null);
  const search = useRef({ text: "", time: 0 });
  const [active, highlight] = useState(-1);
  const [above, flip] = useState(false);
  const open = active >= 0;

  function show(index = options.indexOf(value)) {
    const rect = root.current!.getBoundingClientRect();
    const below = window.innerHeight - rect.bottom;
    flip(below < Math.min(268, options.length * 44 + 20) && rect.top > below);
    highlight(index);
  }
  function close() {
    highlight(-1);
    search.current.text = "";
  }
  function pick(option: string) {
    onChange(option);
    close();
  }

  useEffect(() => {
    if (!open) return;
    function dismiss(event: PointerEvent) {
      if (!root.current?.contains(event.target as Node)) close();
    }
    document.addEventListener("pointerdown", dismiss);
    return () => document.removeEventListener("pointerdown", dismiss);
  }, [open]);

  useEffect(() => {
    if (open)
      document
        .getElementById(id + active)
        ?.scrollIntoView({ block: "nearest" });
  }, [active, id, open]);

  return (
    <div
      className="dropdown"
      ref={root}
      data-changed={value !== options[0] || undefined}
    >
      {showLabel && <span className="field-label">{label}</span>}
      <button
        type="button"
        role="combobox"
        title={label + " · " + display(value)}
        className="trigger"
        aria-label={label}
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        aria-activedescendant={open ? id + active : undefined}
        onClick={() => (open ? close() : show())}
        onBlur={close}
        onKeyDown={(e) => {
          if (e.metaKey || e.ctrlKey || e.altKey) return;
          switch (e.key) {
            case "Escape":
              close();
              break;
            case "Enter":
            case " ":
              if (open) pick(options[active]);
              else show();
              break;
            case "ArrowDown":
            case "ArrowUp":
              if (!open) show();
              else
                highlight(
                  (active + (e.key === "ArrowDown" ? 1 : -1) + options.length) %
                    options.length,
                );
              break;
            case "Home":
              show(0);
              break;
            case "End":
              show(options.length - 1);
              break;
            default: {
              if (e.key.length !== 1) return;
              const now = Date.now();
              const text =
                (now - search.current.time < 650 ? search.current.text : "") +
                e.key.toLowerCase();
              search.current = { text, time: now };
              const match = options.findIndex(
                (o) =>
                  display(o).toLowerCase().startsWith(text) ||
                  o.toLowerCase().startsWith(text),
              );
              if (match !== -1) show(match);
            }
          }
          e.preventDefault();
        }}
      >
        {icon}
        <span>{display(value)}</span>
        <svg aria-hidden="true" width="15" height="15" viewBox="0 0 16 16">
          <path
            d="M4 6l4 4 4-4"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.6"
            strokeLinecap="round"
          />
        </svg>
      </button>
      {open && (
        <div
          role="listbox"
          aria-label={label}
          id={id}
          className={above ? "menu above" : "menu"}
          onMouseDown={(e) => e.preventDefault()}
        >
          {options.map((option, i) => (
            <div
              key={option}
              role="option"
              id={id + i}
              aria-selected={option === value}
              className={active === i ? "highlight" : ""}
              onPointerMove={(e) => {
                if (e.pointerType === "mouse") highlight(i);
              }}
              onClick={() => pick(option)}
            >
              {display(option)}
              {option === value && (
                <svg
                  aria-hidden="true"
                  width="16"
                  height="16"
                  viewBox="0 0 16 16"
                >
                  <path
                    d="m3 8 3 3 7-7"
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="1.8"
                    strokeLinecap="round"
                  />
                </svg>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
