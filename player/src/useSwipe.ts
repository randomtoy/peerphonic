import { useRef, type PointerEvent, type MouseEvent } from "react";
import { swipeDirection, type Axis } from "./gesture";

// Bind to a dedicated surface only. Scrolling and pinch zoom remain native.
export function useSwipe(
  axis: Axis,
  negative?: () => void,
  positive?: () => void,
) {
  const start = useRef<{
    id: number;
    x: number;
    y: number;
    time: number;
    surface: HTMLElement;
    reduced: boolean;
  } | null>(null);
  const ignoreClick = useRef(false);

  function cancel() {
    start.current?.surface.style.removeProperty("transform");
    start.current?.surface.removeAttribute("data-dragging");
    start.current = null;
  }
  return {
    onPointerDown(e: PointerEvent<HTMLElement>) {
      ignoreClick.current = false;
      if (e.pointerType === "mouse" || !e.isPrimary || e.button !== 0)
        return cancel();
      if (!negative && !positive) return;
      const el = e.currentTarget;
      if (
        e.target instanceof Element &&
        e.target.closest("button") &&
        !el.matches("button")
      )
        return;
      el.setPointerCapture(e.pointerId);
      start.current = {
        id: e.pointerId,
        x: e.clientX,
        y: e.clientY,
        time: e.timeStamp,
        surface: el.closest<HTMLElement>(".sheet,.mini-bar") ?? el,
        reduced: matchMedia("(prefers-reduced-motion: reduce)").matches,
      };
    },
    onPointerMove(e: PointerEvent<HTMLElement>) {
      const s = start.current;
      if (!s || s.id !== e.pointerId) return;
      const dx = e.clientX - s.x,
        dy = e.clientY - s.y;
      const distance = axis === "x" ? dx : dy;
      if (Math.hypot(dx, dy) > 9) ignoreClick.current = true;
      if (s.reduced || !ignoreClick.current) return;
      const allowed = distance < 0 ? negative : positive;
      const amount = Math.max(
        -74,
        Math.min(74, distance * (allowed ? 0.48 : 0.1)),
      );
      s.surface.setAttribute("data-dragging", "");
      s.surface.style.transform =
        axis === "x"
          ? "translateX(" + amount + "px)"
          : "translateY(" + amount + "px)";
    },
    onPointerUp(e: PointerEvent<HTMLElement>) {
      const s = start.current;
      if (!s || s.id !== e.pointerId) return;
      const direction = swipeDirection(
        axis,
        e.clientX - s.x,
        e.clientY - s.y,
        e.timeStamp - s.time,
      );
      cancel();
      if (!direction) return;
      ignoreClick.current = true;
      if (direction < 0) negative?.();
      else positive?.();
    },
    onPointerCancel: cancel,
    onLostPointerCapture: cancel,
    onClickCapture(e: MouseEvent<HTMLElement>) {
      if (ignoreClick.current && e.detail > 0) {
        e.preventDefault();
        e.stopPropagation();
      }
      ignoreClick.current = false;
    },
  };
}
