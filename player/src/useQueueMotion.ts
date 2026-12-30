import { useLayoutEffect, useRef } from "react";
import type { Track } from "./api";

// Match the actual row nodes, including multiple occurrences of one track.
export function useQueueMotion(
  queue: Track[],
  index: number,
  visible: boolean,
) {
  const list = useRef<HTMLDivElement>(null);
  const positions = useRef(new Map<Element, number>());
  useLayoutEffect(() => {
    const el = list.current;
    if (
      !el ||
      !visible ||
      queue.length - index > 100 ||
      matchMedia("(prefers-reduced-motion: reduce)").matches
    ) {
      positions.current.clear();
      return;
    }
    const rows = Array.from(el.children) as HTMLElement[];
    const next = new Map(rows.map((row) => [row, row.offsetTop]));
    const style = getComputedStyle(el);
    const duration = parseFloat(style.getPropertyValue("--move"));
    const easing = style.getPropertyValue("--ease").trim();
    for (const [row, top] of next) {
      const from = positions.current.get(row);
      if (from === undefined || from === top) continue;
      row.getAnimations().forEach((animation) => animation.cancel());
      row.animate(
        [
          { transform: "translateY(" + (from - top) + "px)" },
          { transform: "none" },
        ],
        { duration, easing },
      );
    }
    positions.current = next;
  }, [queue, index, visible]);
  return list;
}
