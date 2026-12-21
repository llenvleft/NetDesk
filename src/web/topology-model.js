import { polygonError, shapeElement, shapeNames } from "./topology-shapes.js";
import { builtins } from "./topology-art.js";
import { esc } from "./lib.js";

export const colors = {
  teal: "#108c86",
  blue: "#4582c2",
  gray: "#788ea6",
  orange: "#dd7842",
  purple: "#8265cc",
};
export const linkLimits = {
  purpose: 64,
  aliasA: 48,
  aliasB: 48,
  endTextA: 64,
  endTextB: 64,
  centerText: 80,
  portA: 48,
  ipA: 80,
  portB: 48,
  ipB: 80,
  bandwidth: 32,
  vlan: 48,
  notes: 240,
};
export const linkViews = {
  custom: "自定义文字",
  summary: "用途与标注",
  ips: "用途与两端 IP",
  ports: "用途与两端接口",
  label: "仅显示标注",
  none: "隐藏中间标注",
};
export const blank = (name) => ({ name, nodes: [], links: [], zones: [] });
export function initial() {
  const nodes = [
    ["cloud", "互联网", "", -245, 0],
    ["firewall", "边界防火墙", "10.0.0.1", 0, 0],
    ["gateway", "VPN 网关", "10.0.0.2", 245, 0],
    ["server", "应用服务器", "10.0.10.12", -245, 175],
    ["switch", "核心交换机", "10.0.10.1", 0, 175],
    ["db", "数据库", "10.0.10.20", 245, 175],
    ["switch", "接入交换机", "10.0.20.1", -245, 360],
    ["ap", "办公区 AP", "10.0.20.2", 0, 360],
    ["pc", "运维终端", "10.0.20.10", 245, 360],
  ].map(([icon, name, ip, x, y]) => ({ icon, name, ip, x, y }));
  const links = [
    [0, 1, "WAN", "blue"],
    [1, 2, "IPsec", "purple", true],
    [1, 4, "10 G", "teal"],
    [3, 4, "10 G", "teal"],
    [4, 5, "10 G", "teal"],
    [4, 6, "", "blue"],
    [4, 7, "", "blue"],
    [4, 8, "", "blue"],
  ].map(([a, b, label, color, dashed = false]) => ({
    a,
    b,
    label,
    color,
    dashed,
    elbow: true,
  }));
  Object.assign(links[0], {
    purpose: "公网出口",
    portA: "运营商侧",
    ipA: "192.0.2.1/30",
    portB: "GE0/0/1",
    ipB: "192.0.2.2/30",
    bandwidth: "1 Gbps",
    useCenter: true,
    centerText: "互联网专线",
    endTextA: "运营商交付",
    endTextB: "主用出口",
  });
  Object.assign(links[2], {
    purpose: "核心互联",
    portA: "XGE0/0/1",
    ipA: "10.0.1.1/30",
    portB: "XGE1/0/1",
    ipB: "10.0.1.2/30",
    bandwidth: "10 Gbps",
    vlan: "100",
    notes: "防火墙至核心交换机的三层互联",
  });
  return {
    version: 1,
    icons: [],
    maps: [{ name: "示例 · 办公网", nodes, links, zones: [] }],
    current: 0,
  };
}

function requireValid(v) {
  if (!v) throw Error("拓扑文件格式错误，请选择 NetDesk 导出的 JSON 文件");
}
function text(v, max) {
  requireValid(
    typeof v === "string" && v.length <= max && !/[\u0000-\u001f]/.test(v),
  );
  return v;
}
const index = (i, list) => Number.isInteger(i) && i >= 0 && i < list.length;
const coord = (v) => Number.isFinite(v) && Math.abs(v) <= 100000;
// Construct clean records only. Imported projects never supply SVG markup or URLs.
export function workspace(raw) {
  requireValid(
    raw?.version === 1 &&
      Array.isArray(raw.icons) &&
      raw.icons.length <= 100 &&
      Array.isArray(raw.maps) &&
      raw.maps.length <= 100 &&
      index(raw.current, raw.maps),
  );
  const ids = new Set(builtins.map((x) => x.id));
  const icons = raw.icons.map((item) => {
    const id = text(item.id, 48),
      name = text(item.name, 32),
      png = item.png;
    requireValid(
      /^u[a-z0-9]+$/.test(id) &&
        !ids.has(id) &&
        typeof png === "string" &&
        png.length <= 256000 &&
        /^data:image\/png;base64,iVBORw0KGgo[A-Za-z0-9+/]+=*$/.test(png),
    );
    const head = atob(png.slice(22, 54));
    const size = (i) =>
      [0, 1, 2, 3].reduce((n, j) => n * 256 + head.charCodeAt(i + j), 0);
    requireValid(
      size(16) > 0 && size(16) <= 192 && size(20) > 0 && size(20) <= 192,
    );
    ids.add(id);
    return { id, name, png };
  });
  const maps = raw.maps.map((d) => {
    requireValid(
      Array.isArray(d.nodes) &&
        d.nodes.length <= 500 &&
        Array.isArray(d.links) &&
        d.links.length <= 1000,
    );
    const nodes = d.nodes.map(({ icon, name, ip, x, y }) => {
      requireValid(ids.has(icon) && coord(x) && coord(y));
      return { icon, name: text(name, 48), ip: text(ip, 64), x, y };
    });
    const links = d.links.map((rawLink) => {
      const { a, b, label, color, dashed, elbow, display } = rawLink;
      requireValid(
        index(a, nodes) &&
          index(b, nodes) &&
          a !== b &&
          typeof color === "string" &&
          Object.hasOwn(colors, color) &&
          typeof dashed === "boolean" &&
          typeof elbow === "boolean",
      );
      const link = { a, b, label: text(label, 48), color, dashed, elbow };
      // Older drawings only have a label. Additional fields are optional.
      for (const [key, max] of Object.entries(linkLimits)) {
        if (Object.hasOwn(rawLink, key)) link[key] = text(rawLink[key], max);
      }
      for (const key of ["showEnds", "useCenter"]) {
        if (rawLink[key] === undefined) continue;
        requireValid(typeof rawLink[key] === "boolean");
        link[key] = rawLink[key];
      }
      for (const key of ["offsetA", "offsetB"]) {
        if (rawLink[key] === undefined) continue;
        const point = rawLink[key];
        requireValid(coord(point?.x) && coord(point?.y));
        link[key] = { x: point.x, y: point.y };
      }
      if (display !== undefined) {
        requireValid(
          typeof display === "string" &&
            display !== "custom" &&
            Object.hasOwn(linkViews, display),
        );
        link.display = display;
      }
      return link;
    });
    const rawZones = d.zones === undefined ? [] : d.zones;
    requireValid(Array.isArray(rawZones) && rawZones.length <= nodes.length);
    const assigned = new Set();
    const zones = rawZones.map(({ name, color, members, shape, points }) => {
      const geometry = {};
      if (shape !== undefined) {
        requireValid(
          typeof shape === "string" && Object.hasOwn(shapeNames, shape),
        );
        geometry.shape = shape;
      }
      if (shape === "polygon") {
        requireValid(!polygonError(points));
        geometry.points = points.map(({ x, y }) => ({ x, y }));
      } else requireValid(points === undefined);
      requireValid(typeof color === "string" && /^#[0-9a-f]{6}$/i.test(color));
      requireValid(
        Array.isArray(members) &&
          members.length &&
          members.length <= nodes.length,
      );
      for (const i of members) {
        requireValid(index(i, nodes) && !assigned.has(i));
        assigned.add(i);
      }
      return {
        name: text(name, 32).trim() || "未命名区域",
        color: color.toLowerCase(),
        members: [...members],
        ...geometry,
      };
    });
    return { name: text(d.name, 36), nodes, links, zones };
  });
  return { version: 1, icons, maps, current: raw.current };
}
// Regions follow their members, including the space needed for device labels.
function zoneBoxes({ nodes, zones = [], links }) {
  if (!zones.length) return [];
  // Reserve the part of the title row crossed by links entering from above.
  const incoming = nodes.map(() => []);
  for (const { a, b, elbow } of links) {
    const [lo, hi] = nodes[a].y > nodes[b].y ? [a, b] : [b, a];
    const n = nodes[lo],
      other = nodes[hi],
      dy = n.y - other.y;
    if (dy <= 100) continue;
    const slope = elbow ? 0 : (other.x - n.x) / dy;
    incoming[lo].push({ x: n.x + 57 * slope, span: 10 + 13 * Math.abs(slope) });
  }
  return zones.map(({ members, name, color, shape, points }, i) => {
    let left = Infinity,
      right = -Infinity,
      top = Infinity,
      bottom = -Infinity;
    for (const j of members) {
      const n = nodes[j];
      const pad = Math.min(
        104,
        Math.max(74, 14 + Math.max(n.name.length * 7.5, n.ip.length * 5)),
      );
      left = Math.min(left, n.x - pad);
      right = Math.max(right, n.x + pad);
      top = Math.min(top, n.y - 78);
      bottom = Math.max(bottom, n.y + (n.ip ? 82 : 66));
    }
    if (shape === "polygon") {
      const xs = points.map((p) => p.x),
        ys = points.map((p) => p.y);
      left = Math.min(...xs);
      right = Math.max(...xs);
      top = Math.min(...ys);
      bottom = Math.max(...ys);
    } else if (shape === "ellipse") {
      // Expand the ellipse until the icon and label corners fit.
      const cx = (left + right) / 2,
        cy = (top + bottom) / 2;
      const rx = (right - left) / 2,
        ry = (bottom - top) / 2;
      let factor = 1;
      for (const j of members) {
        const n = nodes[j];
        const dx =
          Math.abs(n.x - cx) +
          Math.min(
            96,
            Math.max(43, 8 + n.name.length * 7.5, n.ip.length * 4.5),
          );
        const dy = Math.max(cy - n.y + 37, n.y - cy + (n.ip ? 73 : 57));
        factor = Math.max(factor, Math.hypot(dx / rx, dy / ry));
      }
      left = cx - rx * factor;
      right = cx + rx * factor;
      top = cy - ry * factor;
      bottom = cy + ry * factor;
    }
    const title = name.trim() || "未命名区域";
    const width = Math.min(
      Math.max(84, right - left - 16),
      Math.max(
        74,
        36 +
          Array.from(title).reduce(
            (a, c) => a + (c.charCodeAt(0) > 255 ? 14 : 9),
            0,
          ),
      ),
    );
    const entries = members
      .filter((j) => nodes[j].y === top + 78)
      .flatMap((j) => incoming[j])
      .sort((a, b) => a.x - b.x);
    let x = left + 8;
    for (const entry of entries) {
      if (x + width <= entry.x - entry.span) break;
      x = Math.max(x, entry.x + entry.span);
    }
    if (x + width > right - 8) x = left + 8;
    const tag = { x: x + width / 2, y: top + 21, w: width, h: 26 };
    if (shape === "polygon") {
      const highest = points
        .filter((p) => p.y === top)
        .sort((a, b) => a.x - b.x)[0];
      tag.x = Math.max(
        left + width / 2,
        Math.min(right - width / 2, highest.x + width / 2 + 8),
      );
      tag.y = top;
    } else if (shape === "ellipse") {
      const cx = (left + right) / 2;
      const incomingAtTop = members
        .filter((j) => nodes[j].y < top + 140)
        .flatMap((j) => incoming[j]);
      const offsets = [0, -0.12, 0.12, -0.23, 0.23].map(
        (k) => cx + k * (right - left),
      );
      tag.x =
        offsets.find((x) =>
          incomingAtTop.every((e) => Math.abs(x - e.x) > width / 2 + e.span),
        ) ?? cx;
      tag.y = top + 27;
    }
    return { i, left, top, right, bottom, title, color, tag, shape, points };
  });
}
export function zoneCorners(doc, index) {
  const { left, right, top, bottom } = zoneBoxes(doc)[index];
  return [
    { x: left, y: top },
    { x: right, y: top },
    { x: right, y: bottom },
    { x: left, y: bottom },
  ];
}
function zoneArt(geometry, selected) {
  const { i, title, color, tag } = geometry;
  const box = shapeElement(geometry);
  const x = tag.x - tag.w / 2,
    y = tag.y - tag.h / 2;
  const pale =
    [1, 3, 5].reduce(
      (v, j, k) =>
        v + parseInt(color.slice(j, j + 2), 16) * [0.299, 0.587, 0.114][k],
      0,
    ) > 196;
  return `<g data-zone="${i}"><title>${esc(title)} · 拖动标题或边框移动区域</title>
    <${box} fill="${color}" fill-opacity="${selected ? 0.14 : 0.075}" stroke="${color}" stroke-width="${selected ? 2.5 : 1.6}" ${selected ? "" : 'stroke-dasharray="7 4"'} pointer-events="none"/>
    <${box} fill="none" stroke="${pale ? "#42576e" : "transparent"}" stroke-opacity=".28" stroke-width="1" pointer-events="none"/>
    <${box} fill="none" stroke="transparent" stroke-width="10" pointer-events="stroke"/>
    <g data-zone-title="${i}"><rect x="${x}" y="${y}" width="${tag.w}" height="26" rx="7" fill="#fff" stroke="${pale ? "#a3b4c4" : color}" stroke-opacity=".6"/>
    <rect x="${x + 9}" y="${y + 7}" width="5" height="12" rx="2.5" fill="${color}" stroke="#233957" stroke-opacity=".18"/>
    ${label(title, tag.x + 6, y + 18, 14, "#193752", 650, tag.w - 29)}</g></g>`;
}

export function bounds(doc) {
  const { nodes, links } = doc,
    boxes = zoneBoxes(doc);
  const xs = nodes.map((n) => n.x),
    ys = nodes.map((n) => n.y);
  let left = Math.min(...xs) - 112,
    right = Math.max(...xs) + 112;
  let top = Math.min(...ys) - 62,
    bottom = Math.max(...ys) + 98;
  for (const b of boxes) {
    left = Math.min(left, b.left - 20, b.tag.x - b.tag.w / 2 - 20);
    right = Math.max(right, b.right + 20, b.tag.x + b.tag.w / 2 + 20);
    top = Math.min(top, b.top - 20, b.tag.y - b.tag.h / 2 - 20);
    bottom = Math.max(bottom, b.bottom + 20);
  }
  for (const { x, y, w, h } of layoutLinks(nodes, links, boxes).tags) {
    left = Math.min(left, x - w / 2 - 25);
    right = Math.max(right, x + w / 2 + 25);
    top = Math.min(top, y - h / 2 - 25);
    bottom = Math.max(bottom, y + h / 2 + 25);
  }
  return { left, top, w: right - left, h: bottom - top };
}

export function glyph(item) {
  return (
    item.svg ??
    `<image width="72" height="60" preserveAspectRatio="xMidYMid meet" href="${item.png}"/>`
  );
}
const font =
  "-apple-system, BlinkMacSystemFont, PingFang SC, Microsoft YaHei, sans-serif";
function label(str, x, y, size, color, weight, max) {
  const width =
    Array.from(str).reduce(
      (n, c) => n + (c.charCodeAt(0) > 255 ? 1 : 0.62),
      0,
    ) * size;
  return `<text x="${x}" y="${y}" font-size="${size}" font-weight="${weight}" fill="${color}" ${width > max ? `textLength="${max}" lengthAdjust="spacingAndGlyphs"` : ""}>${esc(str)}</text>`;
}
function linkPath(a, b, elbow) {
  const dx = b.x - a.x,
    dy = b.y - a.y;
  const vertical = Math.abs(dy) > 100;
  const x1 = a.x,
    x2 = b.x;
  const y1 = a.y + (dy > 0 ? (a.ip ? 69 : 52) : -34);
  const y2 = b.y + (dy > 0 ? -34 : b.ip ? 69 : 52);
  if (vertical && elbow) {
    const mid = (y1 + y2) / 2;
    return [
      `M${x1} ${y1}V${mid}H${x2}V${y2}`,
      (x1 + x2) / 2,
      mid,
      [x1, y1],
      [x2, y2],
    ];
  }
  if (elbow && Math.abs(dx) > 85) {
    const mid = (x1 + x2) / 2,
      gap = Math.sign(dx) * 40;
    return [
      `M${x1 + gap} ${a.y}H${mid}V${b.y}H${x2 - gap}`,
      mid,
      (a.y + b.y) / 2,
      [x1 + gap, a.y],
      [x2 - gap, b.y],
    ];
  }
  const point = (n, k) => {
    const t = Math.min(
      0.48,
      40 / (Math.abs(dx) || 0.01),
      (dy * k > 0 ? (n.ip ? 69 : 52) : 34) / (Math.abs(dy) || 0.01),
    );
    return [n.x + dx * k * t, n.y + dy * k * t];
  };
  const [x, y] = point(a, 1),
    [u, v] = point(b, -1);
  return [`M${x} ${y}L${u} ${v}`, (x + u) / 2, (y + v) / 2, [x, y], [u, v]];
}
function linkLines(l) {
  const purpose = l.purpose?.trim(),
    mark = l.label.trim();
  if (l.useCenter) return [l.centerText?.trim()].filter(Boolean);
  if (l.display === "none") return [];
  if (l.display === "label") return [mark].filter(Boolean);
  if (l.display === "ips" || l.display === "ports") {
    const prefix = l.display === "ips" ? "ip" : "port";
    return [
      purpose || mark,
      ...["A", "B"].map((end) => {
        const value = l[prefix + end]?.trim();
        return value && `${end}  ${value}`;
      }),
    ].filter(Boolean);
  }
  return [[...new Set([purpose, mark].filter(Boolean))].join(" · ")].filter(
    Boolean,
  );
}
export function endpointName(l, side, nodes) {
  return l["alias" + side]?.trim() || nodes[side === "A" ? l.a : l.b].name;
}
export function showEnds(l) {
  return l.showEnds ?? l.display !== "none";
}
function linkTitle(l, nodes) {
  const endpoint = (end) =>
    [
      end + "  " + endpointName(l, end, nodes),
      l["port" + end],
      l["ip" + end],
      l["endText" + end],
    ]
      .filter(Boolean)
      .join("  ·  ");
  return [
    l.purpose,
    l.centerText,
    l.label,
    endpoint("A"),
    endpoint("B"),
    l.bandwidth && "带宽 " + l.bandwidth,
    l.vlan && "VLAN " + l.vlan,
    l.notes,
  ]
    .filter(Boolean)
    .join("\n");
}
function tagSize(lines) {
  const width = Math.max(
    ...lines.map((line) =>
      Array.from(line).reduce(
        (sum, c) => sum + (c.charCodeAt(0) > 255 ? 13 : 7.6),
        16,
      ),
    ),
  );
  return { w: Math.min(160, width), h: 22 + (lines.length - 1) * 15 };
}
function linkCard({ lines, x, y, w, h }, color) {
  return `<rect x="${x - w / 2}" y="${y - h / 2}" width="${w}" height="${h}" rx="6" fill="white" stroke="${color}" stroke-opacity=".5"/>${lines.map((line, j) => label(line, x, y - h / 2 + 15 + j * 15, j ? 11.5 : 12, j ? "#405f79" : color, j ? 500 : 600, w - 12)).join("")}`;
}
// Labels follow the actual line ends, including straight and reversed links.
// Prefer a nearby free side, leaving the device and middle caption visible.
function autoPosition(tag, node, occupied) {
  const { ax, ay, w, h } = tag;
  const vx = ax - node.x,
    vy = ay - node.y;
  const vertical = Math.abs(vy) > Math.abs(vx);
  const sign = Math.sign(vertical ? vy : vx) || 1;
  const along = (vertical ? h : w) / 2,
    across = (vertical ? w : h) / 2;
  let best,
    least = Infinity;
  for (const distance of [9, 34, 60]) {
    for (const shift of [0, along + 2, -along - 2]) {
      for (const side of [-1, 1]) {
        const a = sign * shift,
          b = side * (across + distance);
        const x = ax + (vertical ? b : a),
          y = ay + (vertical ? a : b);
        let cost = 0;
        for (const box of occupied) {
          const dx = (w + box.w) / 2 + 4 - Math.abs(x - box.x);
          if (dx <= 0) continue;
          const dy = (h + box.h) / 2 + 4 - Math.abs(y - box.y);
          if (dy > 0) cost += dx * dy;
          if (cost >= least) break;
        }
        if (!cost) return { x, y };
        if (cost < least) {
          least = cost;
          best = { x, y };
        }
      }
    }
  }
  return best;
}
function layoutLinks(nodes, links, boxes) {
  const occupied = nodes.map((n) => ({
    x: n.x,
    y: n.y + 15,
    w: 96,
    h: n.ip ? 106 : 88,
  }));
  for (const box of boxes) occupied.push(box.tag);
  const tags = [];
  const paths = links.map((l, i) => {
    const [path, x, y, a, b] = linkPath(nodes[l.a], nodes[l.b], l.elbow);
    const lines = linkLines(l);
    const card = lines.length ? { lines, x, y, ...tagSize(lines) } : null;
    if (card) occupied.push(card);
    if (showEnds(l))
      for (const side of ["A", "B"]) {
        const lines = [
          l["port" + side]?.trim(),
          l["endText" + side]?.trim(),
        ].filter(Boolean);
        if (!lines.length) continue;
        const [ax, ay] = side === "A" ? a : b;
        const tag = { side, i, ax, ay, lines, ...tagSize(lines) };
        const offset = l["offset" + side];
        if (offset) {
          tag.x = ax + offset.x;
          tag.y = ay + offset.y;
          occupied.push(tag);
        }
        tags.push(tag);
      }
    return { path, card };
  });
  for (const tag of tags) {
    if (tag.x !== undefined) continue;
    const l = links[tag.i];
    Object.assign(
      tag,
      autoPosition(tag, nodes[tag.side === "A" ? l.a : l.b], occupied),
    );
    occupied.push(tag);
  }
  return { paths, tags };
}
export function artwork(doc, items, selection = {}) {
  const boxes = zoneBoxes(doc);
  const backdrop = boxes
    .map((b) =>
      b.i === selection.draftZone ? "" : zoneArt(b, b.i === selection.zone),
    )
    .join("");
  const { paths, tags } = layoutLinks(doc.nodes, doc.links, boxes);
  const lines = paths
    .map(({ path: p, card }, i) => {
      const l = doc.links[i],
        color = colors[l.color];
      return `<g data-edge="${i}"><title>${esc(linkTitle(l, doc.nodes))}</title><path d="${p}" fill="none" stroke="${selection.edge === i ? "#bdece5" : "transparent"}" stroke-width="${selection.edge === i ? 9 : 15}" stroke-linejoin="round"/>
  <path d="${p}" fill="none" stroke="${color}" stroke-width="2.5" stroke-linejoin="round" ${l.dashed ? 'stroke-dasharray="7 5"' : ""}/>${card ? `<g data-center="${i}">${linkCard(card, color)}</g>` : ""}</g>`;
    })
    .join("");
  const leaders = tags
    .map(({ ax, ay, x, y, i }) => {
      const color = colors[doc.links[i].color];
      return `<g pointer-events="none"><path d="M${ax} ${ay}L${x} ${y}" stroke="${color}" stroke-width="1.2" opacity=".65"/><circle cx="${ax}" cy="${ay}" r="3" fill="${color}"/></g>`;
    })
    .join("");
  const links = leaders + lines;
  const ends = tags
    .map((t) => {
      const l = doc.links[t.i];
      return `<g data-end="${t.side}" data-link="${t.i}" data-x="${t.x - t.ax}" data-y="${t.y - t.ay}"><title>${esc(endpointName(l, t.side, doc.nodes) + " · " + t.lines.join(" · "))}&#10;拖动调整位置，点击编辑</title>${linkCard(t, colors[l.color])}</g>`;
    })
    .join("");

  const edge = doc.links[selection.edge];
  const nodes = doc.nodes
    .map((n, i) => {
      const end = edge?.a === i ? "A" : edge?.b === i ? "B" : "";
      const selected = selection.node === i;
      return `<g transform="translate(${n.x} ${n.y})" data-node="${i}"><title>${esc(n.name)} ${esc(n.ip)}</title>
  <rect x="-44" y="-35" width="88" height="70" rx="13" fill="${selected ? "#e1f6f3" : "transparent"}" stroke="${selected ? "#0d9b8e" : "none"}" stroke-width="2"/>
  <g transform="translate(-36 -30)">${glyph(items.get(n.icon))}</g>
  ${end ? `<circle cx="-36" cy="-25" r="11" fill="${end === "A" ? "#087f74" : "#3569ad"}" stroke="white" stroke-width="2"/>${label(end, -36, -21, 12, "#fff", 650, 16)}` : ""}
  ${label(n.name, 0, 48, 15, "#173550", 600, 178)}${label(n.ip, 0, 65, 13, "#55718d", 450, 180)}</g>`;
    })
    .join("");
  return `<g text-anchor="middle" font-family="${font}">${backdrop}${links}${nodes}${ends}</g>`;
}
export async function imageFrom(blob) {
  const url = URL.createObjectURL(blob),
    img = new Image();
  try {
    await new Promise((resolve, reject) => {
      img.onload = resolve;
      img.onerror = () => reject(Error("无法读取图片"));
      img.src = url;
    });
    return img;
  } finally {
    URL.revokeObjectURL(url);
  }
}
export async function asIcon(file, info) {
  if (
    file.size > 4 * 1024 * 1024 ||
    !/\.(svg|png|jpe?g|webp|gif|bmp|ico)$/i.test(file.name)
  )
    throw Error(
      "请选择不超过 4 MB 的 PNG、JPEG、WebP、SVG、GIF、BMP 或 ICO 图片",
    );
  // SVG is decoded only as an image in the browser's restricted image context.
  const img = await imageFrom(file);
  if (!img.width || !img.height || img.width * img.height > 32000000)
    throw Error("图片尺寸无效或过大");
  if (info)
    info.likely =
      img.width / img.height >= 0.25 &&
      img.width / img.height <= 4 &&
      Math.max(img.width, img.height) <= 1200;
  const c = document.createElement("canvas"),
    s = 192 / Math.max(img.width, img.height);
  c.width = Math.max(1, Math.round(img.width * s));
  c.height = Math.max(1, Math.round(img.height * s));
  c.getContext("2d").drawImage(img, 0, 0, c.width, c.height);
  return {
    id: "u" + crypto.randomUUID().replaceAll("-", ""),
    name:
      file.name
        .replace(/\.[^.]+$/, "")
        .replace(/[\u0000-\u001f]/g, "")
        .slice(0, 32) || "自定义",
    png: c.toDataURL("image/png"),
  };
}
export async function pngFile(doc, items) {
  if (!doc.nodes.length) throw Error("请先添加设备");
  const { left, top, w, h } = bounds(doc),
    c = document.createElement("canvas");
  const scale = Math.min(3, 4096 / Math.max(w, h));
  c.width = Math.ceil(w * scale);
  c.height = Math.ceil(h * scale);
  // WebKit may skip a nested SVG <image> when rasterizing. Composite
  // embedded PNGs directly instead, keeping the SVG layer purely vector.
  const vectors = new Map(items),
    bitmaps = new Map();
  const nodes = doc.nodes.map((n) => ({ ...n }));
  for (const { icon } of nodes) {
    const item = items.get(icon);
    if (!item.png || bitmaps.has(icon)) continue;
    const img = new Image();
    img.src = item.png;
    bitmaps.set(icon, img);
    vectors.set(icon, { svg: "" });
  }
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${c.width}" height="${c.height}" viewBox="${left} ${top} ${w} ${h}">${artwork(doc, vectors)}</svg>`;
  const img = await imageFrom(
    new Blob([svg], { type: "image/svg+xml;charset=utf-8" }),
  );
  const ctx = c.getContext("2d");
  ctx.fillStyle = "white";
  ctx.fillRect(0, 0, c.width, c.height);
  ctx.drawImage(img, 0, 0);
  const ratio = Math.min(c.width / w, c.height / h);
  ctx.translate((c.width - ratio * w) / 2, (c.height - ratio * h) / 2);
  ctx.scale(ratio, ratio);
  await Promise.all([...bitmaps.values()].map((pic) => pic.decode()));
  for (const n of nodes) {
    const pic = bitmaps.get(n.icon);
    if (!pic) continue;
    const s = Math.min(72 / pic.width, 60 / pic.height);
    ctx.drawImage(
      pic,
      n.x - left - (pic.width * s) / 2,
      n.y - top - (pic.height * s) / 2,
      pic.width * s,
      pic.height * s,
    );
  }
  return new Promise((resolve, reject) =>
    c.toBlob((b) => (b ? resolve(b) : reject(Error("无法生成 PNG 图片")))),
  );
}
