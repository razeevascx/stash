import { useMemo, useState } from "react";
export function useBatch() {
  const [ids, setIds] = useState<Set<string>>();
  return useMemo(() => ({
    ids,
    setIds,
    toggle: (id: string, title: string) =>
      ids && (
        <button
          className="pick-item"
          aria-pressed={ids.has(id)}
          aria-label={"Select " + title}
          onClick={() => {
            const next = new Set(ids);
            if (next.has(id)) next.delete(id);
            else next.add(id);
            setIds(next);
          }}
        >
          {ids.has(id) ? "Selected" : "Select"}
        </button>
      ),
  }), [ids]);
}
