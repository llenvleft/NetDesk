// Geometry uses drawing coordinates so zoom and viewport changes are lossless.
export const shapeNames = {
  round: "圆角矩形",
  rect: "矩形",
  ellipse: "椭圆",
  polygon: "自定义",
};
export const vertexLimit = 128;
const cross = (a, b, c) =>
  (b.x - a.x) * (c.y - a.y) - (b.y - a.y) * (c.x - a.x);
const onSegment = (p, a, b) =>
  cross(a, b, p) === 0 &&
  p.x >= Math.min(a.x, b.x) &&
  p.x <= Math.max(a.x, b.x) &&
  p.y >= Math.min(a.y, b.y) &&
  p.y <= Math.max(a.y, b.y);
function intersects(a, b, c, d) {
  return (
    onSegment(a, c, d) ||
    onSegment(b, c, d) ||
    onSegment(c, a, b) ||
    onSegment(d, a, b) ||
    (cross(a, b, c) * cross(a, b, d) < 0 && cross(c, d, a) * cross(c, d, b) < 0)
  );
}
export function polygonError(points) {
  if (
    !Array.isArray(points) ||
    points.length < 3 ||
    points.length > vertexLimit
  )
    return "需要 3 至 128 个顶点";
  const n = points.length;
  if (
    points.some(
      (p) =>
        ![p?.x, p?.y].every((v) => Number.isFinite(v) && Math.abs(v) <= 100000),
    )
  )
    return "顶点坐标超出范围";
  for (let i = 0; i < n; i++) {
    const a = points[i],
      b = points[(i + 1) % n],
      c = points[(i + 2) % n];
    if (onSegment(a, b, c) || onSegment(c, a, b)) return "请移开重叠的顶点或边";
    for (let j = i + 2; j < n; j++) {
      if (i === 0 && j === n - 1) continue;
      if (intersects(a, b, points[j], points[(j + 1) % n]))
        return "边界不能交叉，请拖动顶点调整";
    }
  }
  return "";
}
// An icon is selected when its center is inside or on the boundary.
export function inPolygon(p, points) {
  let inside = false;
  for (let i = 0, j = points.length - 1; i < points.length; j = i++) {
    const a = points[j],
      b = points[i];
    if (onSegment(p, a, b)) return true;
    if (
      a.y > p.y !== b.y > p.y &&
      p.x < a.x + ((b.x - a.x) * (p.y - a.y)) / (b.y - a.y)
    )
      inside = !inside;
  }
  return inside;
}
export const pointList = (points) =>
  points.map((p) => p.x + "," + p.y).join(" ");
export function shapeElement({ shape, points, left, right, top, bottom }) {
  const w = right - left,
    h = bottom - top;
  if (shape === "polygon") return `polygon points="${pointList(points)}"`;
  if (shape === "ellipse")
    return `ellipse cx="${left + w / 2}" cy="${top + h / 2}" rx="${w / 2}" ry="${h / 2}"`;
  return `rect x="${left}" y="${top}" width="${w}" height="${h}" rx="${shape === "rect" ? 0 : 15}"`;
}
