import { useEffect, useRef } from "react";
import { media } from "./api";

// Reduce once, then let the browser interpolate a tiny texture. A full-screen
// blur would need filtering again while the page moves under the controls.
function texture(image: HTMLImageElement) {
  const tile = document.createElement("canvas");
  tile.width = tile.height = 6;
  const ctx = tile.getContext("2d");
  if (!ctx) return;
  ctx.imageSmoothingQuality = "high";
  ctx.drawImage(image, 0, 0, 6, 6);
  return tile;
}

export function Backdrop({ cover }: { cover?: string }) {
  const root = useRef<HTMLDivElement>(null);
  const recent = useRef(new Map<string, HTMLCanvasElement>());
  useEffect(() => {
    const element = root.current!;
    function paint(tile?: HTMLCanvasElement) {
      if (!tile) {
        element.removeAttribute("data-layer");
        return;
      }
      const next = element.dataset.layer === "0" ? 1 : 0;
      const canvas = element.children[next] as HTMLCanvasElement;
      const context = canvas.getContext("2d");
      if (!context) return;
      context.clearRect(0, 0, 64, 64);
      context.drawImage(tile, 0, 0, 64, 64);
      element.dataset.layer = String(next);
    }
    if (!cover) return paint();
    const cache = recent.current;
    const cached = cache.get(cover);
    if (cached) return paint(cached);
    const image = new Image();
    image.onload = () => {
      const tile = texture(image);
      if (tile) {
        if (cache.size >= 8) cache.delete(cache.keys().next().value!);
        cache.set(cover, tile);
      }
      paint(tile);
    };
    image.onerror = () => paint();
    image.src = media("getCoverArt", cover) + "&size=64";
    return () => {
      image.onload = image.onerror = null;
    };
  }, [cover]);
  return (
    <div ref={root} className="wall" aria-hidden="true">
      <canvas width="64" height="64" />
      <canvas width="64" height="64" />
    </div>
  );
}
