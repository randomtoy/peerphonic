export type Axis = "x" | "y";

export function swipeDirection(
  axis: Axis,
  dx: number,
  dy: number,
  elapsed: number,
) {
  const [along, across] = axis === "x" ? [dx, dy] : [dy, dx];
  if (Math.abs(along) < Math.abs(across) * 1.6) return 0;
  const minimum = elapsed <= 240 ? 38 : 68;
  return Math.abs(along) >= minimum ? Math.sign(along) : 0;
}
