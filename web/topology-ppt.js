import { api } from "./lib.js";
import { imageFrom, asIcon } from "./topology-model.js";

// Interpret a small DrawingML subset on a private canvas. Never insert
// document XML into the page or resolve external relationships.
const children = (node) => Array.from(node?.children || []);
const child = (node, name) => children(node).find((x) => x.localName === name);
const find = (node, name) => node?.getElementsByTagNameNS("*", name)[0];
const attr = (node, k) => node?.getAttribute(k) || "";
const value = (node, key, def = 0) => {
  const v = attr(node, key);
  return v && Number.isFinite(+v) && Math.abs(+v) < 1e10 ? +v : def;
};
const shapeName = (node) => attr(find(node, "cNvPr"), "name");
function position(node) {
  const group = node.localName === "grpSp";
  const prop = child(node, group ? "grpSpPr" : "spPr"),
    tx = child(prop, "xfrm");
  const off = child(tx, "off"),
    ext = child(tx, "ext");
  return {
    prop,
    tx,
    x: value(off, "x"),
    y: value(off, "y"),
    w: value(ext, "cx"),
    h: value(ext, "cy"),
  };
}
const theme = {
  dk1: "#1e2c40",
  lt1: "#fff",
  tx1: "#182e45",
  bg1: "#fff",
  accent1: "#4275b6",
  accent2: "#ed7d31",
  accent3: "#a5a5a5",
  accent4: "#ffc000",
  accent5: "#5b9bd5",
  accent6: "#70ad47",
};
function color(node, def) {
  if (child(node, "noFill")) return null;
  const fill = child(node, "solidFill") || child(node, "gradFill");
  const hex = attr(find(fill, "srgbClr"), "val");
  if (/^[a-f0-9]{6}$/i.test(hex)) return "#" + hex;
  const key = attr(find(fill, "schemeClr"), "val");
  return Object.hasOwn(theme, key) ? theme[key] : def;
}
function outline(ctx, prop, w, h) {
  const custom = child(prop, "custGeom");
  if (custom) {
    let any = false;
    for (const path of children(child(custom, "pathLst"))) {
      const sx = w / (value(path, "w") || w),
        sy = h / (value(path, "h") || h);
      for (const seg of children(path)) {
        const pts = children(seg).flatMap((p) => [
          value(p, "x") * sx,
          value(p, "y") * sy,
        ]);
        if (seg.localName === "moveTo" && pts.length === 2) ctx.moveTo(...pts);
        if (seg.localName === "lnTo" && pts.length === 2) {
          ctx.lineTo(...pts);
          any = true;
        }
        if (seg.localName === "cubicBezTo" && pts.length === 6) {
          ctx.bezierCurveTo(...pts);
          any = true;
        }
        if (seg.localName === "quadBezTo" && pts.length === 4) {
          ctx.quadraticCurveTo(...pts);
          any = true;
        }
        if (seg.localName === "close") ctx.closePath();
      }
    }
    return any;
  }
  const preset = attr(child(prop, "prstGeom"), "prst");
  const polys = {
    hexagon: [
      [0.24, 0],
      [0.76, 0],
      [1, 0.5],
      [0.76, 1],
      [0.24, 1],
      [0, 0.5],
    ],
    triangle: [
      [0.5, 0],
      [1, 1],
      [0, 1],
    ],
    rtTriangle: [
      [0, 0],
      [1, 1],
      [0, 1],
    ],
    diamond: [
      [0.5, 0],
      [1, 0.5],
      [0.5, 1],
      [0, 0.5],
    ],
    pentagon: [
      [0.5, 0],
      [1, 0.38],
      [0.8, 1],
      [0.2, 1],
      [0, 0.38],
    ],
    rightArrow: [
      [0, 0.25],
      [0.55, 0.25],
      [0.55, 0],
      [1, 0.5],
      [0.55, 1],
      [0.55, 0.75],
      [0, 0.75],
    ],
    parallelogram: [
      [0.25, 0],
      [1, 0],
      [0.75, 1],
      [0, 1],
    ],
  };
  if (Object.hasOwn(polys, preset)) {
    for (const [a, b] of polys[preset]) ctx.lineTo(a * w, b * h);
    ctx.closePath();
  } else if (preset === "ellipse")
    ctx.ellipse(w / 2, h / 2, w / 2, h / 2, 0, 0, Math.PI * 2);
  else if (preset === "roundRect" && ctx.roundRect)
    ctx.roundRect(0, 0, w, h, Math.min(w, h) / 6);
  else if (preset === "roundRect" || preset === "rect") ctx.rect(0, 0, w, h);
  else if (preset === "line" || preset === "straightConnector1") {
    ctx.moveTo(0, 0);
    ctx.lineTo(w, h);
  } else return false;
  return true;
}

const types = {
  jpg: "jpeg",
  jpeg: "jpeg",
  svg: "svg+xml",
  png: "png",
  gif: "gif",
  webp: "webp",
  bmp: "bmp",
  ico: "x-icon",
};
function pictureFile(media, key) {
  const ext = key.split(".").pop().toLowerCase();
  const bytes = Uint8Array.from(atob(media[key]), (c) => c.charCodeAt(0));
  return new File([bytes], key.split("/").pop(), {
    type: "image/" + types[ext],
  });
}
function references(node, slide) {
  const pics = [];
  for (const kind of ["svgBlip", "blip"]) {
    const ref = Array.from(find(node, kind)?.attributes || []).find(
      (a) => a.localName === "embed",
    )?.value;
    if (ref && Object.hasOwn(slide.Refs, ref)) pics.push(slide.Refs[ref]);
  }
  return pics;
}
function iconLike(w, h, name) {
  if (/背景|整页|background|screenshot|截图/i.test(name)) return false;
  if (!w || !h) return true;
  return w / h >= 0.25 && w / h <= 4 && Math.max(w, h) <= 4.5 * 914400;
}
function safeName(s) {
  return s
    .replace(/[\u0000-\u001f]/g, "")
    .replace(/\.(jpe?g|png|svg|webp|ico|gif|bmp)$/i, "")
    .trim()
    .slice(0, 32);
}
function includeShape(el) {
  return ["sp", "pic", "grpSp", "cxnSp"].includes(el.localName);
}
async function drawing(node, slide, media, signal) {
  const { w, h } = position(node);
  if (w <= 0 || h <= 0) return null;
  const canvas = document.createElement("canvas"),
    scale = 192 / Math.max(w, h);
  canvas.width = Math.max(1, Math.round(w * scale));
  canvas.height = Math.max(1, Math.round(h * scale));
  const ctx = canvas.getContext("2d");
  ctx.scale(canvas.width / w, canvas.height / h);
  let count = 0;
  async function draw(el, level) {
    if (signal.aborted) return false;
    if (++count > 800 || level > 12) throw Error("组合过于复杂");
    const { x, y, w, h, tx, prop } = position(el);
    if (!tx || w < 0 || h < 0 || (!w && !h)) return false;
    ctx.save();
    try {
      if (level) ctx.translate(x, y);
      ctx.translate(w / 2, h / 2);
      ctx.rotate((value(tx, "rot") * Math.PI) / 10800000);
      ctx.scale(value(tx, "flipH") ? -1 : 1, value(tx, "flipV") ? -1 : 1);
      ctx.translate(-w / 2, -h / 2);
      if (el.localName === "grpSp") {
        const offset = child(tx, "chOff"),
          extent = child(tx, "chExt");
        ctx.scale(
          w / (value(extent, "cx") || w),
          h / (value(extent, "cy") || h),
        );
        ctx.translate(-value(offset, "x"), -value(offset, "y"));
        let used = false;
        for (const obj of children(el).filter(includeShape))
          if (await draw(obj, level + 1)) used = true;
        return used;
      }
      const refs = references(el, slide);
      if (refs.length) {
        for (const key of refs) {
          try {
            const img = await imageFrom(pictureFile(media, key));
            if (img.width * img.height > 32000000) continue;
            ctx.drawImage(img, 0, 0, w, h);
            return true;
          } catch {}
        }
        return false;
      }
      if (
        el.localName === "pic" ||
        attr(find(el, "cNvSpPr"), "txBox") === "1" ||
        find(el, "ph")
      )
        return false;
      ctx.beginPath();
      if (!outline(ctx, prop, w, h)) return false;
      const ln = child(prop, "ln");
      const fill = color(prop, "#4477b6"),
        stroke = color(ln, ln ? "#29466b" : null);
      if (fill) {
        ctx.fillStyle = fill;
        ctx.fill("evenodd");
      }
      if (stroke) {
        ctx.lineWidth = value(ln, "w", 12700);
        ctx.strokeStyle = stroke;
        ctx.stroke();
      }
      return !!(fill || stroke);
    } finally {
      ctx.restore();
    }
  }
  if (!(await draw(node, 0))) return null;
  return {
    id: "u" + crypto.randomUUID().replaceAll("-", ""),
    png: canvas.toDataURL("image/png"),
  };
}

export async function readPowerPoint(file, signal, add, report) {
  if (file.size > 32 * 1024 * 1024)
    throw Error("单个 PPT / PPTX 不能超过 32 MB");
  const { Slides, Media, Skipped } = await api(
    "/topology?op=powerpoint",
    file,
    signal,
  );
  report.skipped += Skipped;
  const seen = new Set();
  let draws = 0;
  async function picture(keys, name, source, recommend) {
    for (const key of keys) {
      if (seen.has(key)) {
        report.duplicates++;
        return;
      }
      try {
        const info = {},
          icon = await asIcon(pictureFile(Media, key), info);
        seen.add(key);
        const title = safeName(name) || icon.name;
        const likely = recommend ?? info.likely;

        add({ ...icon, name: title }, source, likely);
        return;
      } catch {}
    }
    report.skipped++;
  }
  if (!Slides.length) {
    for (const key of Object.keys(Media)) {
      if (signal.aborted) return;
      await picture([key], "", "PPT · 图片", undefined);
    }
    return;
  }
  // Return control to the dialog during large batches of vector drawings.
  let lastYield = performance.now();
  for (const slide of Slides) {
    if (performance.now() - lastYield > 50) {
      await new Promise((resolve) => setTimeout(resolve, 0));
      lastYield = performance.now();
    }
    if (signal.aborted) return;
    const xml = new DOMParser().parseFromString(slide.XML, "application/xml");
    const tree = find(xml, "spTree");
    if (!tree || find(xml, "parsererror")) {
      report.skipped++;
      continue;
    }
    const source = `幻灯片 ${slide.Number}`;
    const objects = children(tree).filter(includeShape);
    for (const node of objects) {
      if (signal.aborted) return;
      if (node.localName === "cxnSp" || node.localName === "pic") continue;
      if (
        node.localName === "sp" &&
        (find(node, "t")?.textContent.trim() ||
          find(node, "blip") ||
          find(node, "ph"))
      )
        continue;
      if (draws % 30 === 29)
        await new Promise((resolve) => setTimeout(resolve, 0));
      if (++draws > 300) {
        report.skipped++;
        break;
      }
      const group = node.localName === "grpSp";
      const { w, h } = position(node);
      const name = safeName(shapeName(node)) || "图形 " + draws;
      try {
        const icon = await drawing(node, slide, Media, signal);
        if (icon)
          add(
            { ...icon, name },
            source + (group ? " · 组合" : " · 形状"),
            iconLike(w, h, name) &&
              (group ||
                !!find(node, "custGeom") ||
                !/^(Rectangle|矩形|Oval|椭圆)/i.test(name)),
          );
        else if (group) report.skipped++;
      } catch {
        report.skipped++;
      }
    }
    // Office SVG icons often have a PNG fallback. Prefer the SVG and only
    // use the preview when the vector cannot be decoded.
    const images = [
      ...xml.getElementsByTagNameNS("*", "pic"),
      ...xml.getElementsByTagNameNS("*", "sp"),
    ];
    for (const node of images) {
      if (signal.aborted) return;
      const refs = references(node, slide);
      if (!refs.length) continue;
      const name = shapeName(node),
        { w, h } = position(node);
      await picture(refs, name, source + " · 图片", iconLike(w, h, name));
    }
  }
}
