import {
  shapeNames,
  polygonError,
  vertexLimit,
  inPolygon,
  pointList,
  shapeElement,
} from "./topology-shapes.js";
import { $, api, save, esc, opt, toast, busy } from "./lib.js";
import { icon as I } from "./icons.js";
import { readPowerPoint } from "./topology-ppt.js";
import { builtins } from "./topology-art.js";
import {
  zoneCorners,
  initial,
  blank,
  workspace,
  bounds,
  artwork,
  glyph,
  colors,
  linkLimits,
  linkViews,
  endpointName,
  showEnds,
  asIcon,
  pngFile,
} from "./topology-model.js";

let pending = Promise.resolve();
export const flushTopology = () => pending;
const fileLimit = 15 * 1024 * 1024;
const button = (id, label, icon, cls = "") =>
  `<button id="tp${id}" class="${cls}" title="${label}" aria-label="${label}">${icon ? I(icon, 16) : ""}${cls === "iconOnly" ? "" : label}</button>`;
const action = (id, fn) => {
  $("#tp" + id).onclick = fn;
};
const clip = (v) => Math.max(-100000, Math.min(100000, Math.round(v / 5) * 5));
const snapshot = (d) => JSON.stringify(d);
const inLimit = (data) => new Blob([JSON.stringify(data)]).size <= fileLimit;

export function topology(el) {
  let closed = false,
    dispose;
  el.innerHTML = "<small>正在打开本机图纸…</small>";
  async function load() {
    await pending;
    const raw = await api("/topology?op=load");
    if (closed) return;
    const data = raw ? workspace(raw) : initial();
    dispose = editor(el, data);
  }
  load().catch((err) => {
    if (!closed) el.textContent = "无法打开拓扑图 · " + err.message;
  });
  return () => {
    closed = true;
    dispose?.();
  };
}
function editor(el, data) {
  let active = true,
    doc = data.maps[data.current],
    items,
    selection = {},
    mode = "move",
    drag = null;
  let manualView = false,
    zoom = 1,
    ox = 0,
    oy = 0,
    undo = [],
    redo = [],
    savedDoc = snapshot(doc),
    typingTimer,
    revision = 0;
  const listeners = new AbortController();
  const on = (obj, event, fn, options = {}) =>
    obj.addEventListener(event, fn, { ...options, signal: listeners.signal });
  $("#actions").innerHTML =
    button("New", "新建", "plus") +
    button("Open", "导入图纸", "folder-open") +
    button("JSON", "导出 JSON", "save") +
    button("PNG", "导出 PNG", "download", "primary");
  el.innerHTML = `<section id="topology" class="card pad0">
 <div class="tpToolbar">
 <select id="tpMaps" aria-label="切换图纸"></select>
 <div class="tpGroup">${button("Move", "选择", "scan-line")}${button("Link", "连线", "workflow")}${button("Zone", "区域", "zone")}</div>
 <div class="tpGroup">${button("Undo", "撤销", "rotate-ccw", "iconOnly")}${button("Redo", "重做", "rotate-ccw", "iconOnly")}</div>
 <span class="grow"></span>
 <div class="tpGroup"><button id="tpMinus" title="缩小">−</button><button id="tpScale" title="还原至 100%"></button><button id="tpPlus" title="放大">＋</button></div>
 ${button("Fit", "适应画布", "scan-line")}</div>
 <div class="tpWork">
 <div class="tpLibrary"><div class="tpLibHead"><b>设备图标</b>${button("Import", "导入", "upload", "text")}</div>
 <div class="tpFormats" title="图片每张最多 4 MB，演示文稿每份最多 32 MB">PNG · JPG/JPEG · SVG<br>WebP · GIF · BMP · ICO<br><b>PPT / PPTX</b> 自动提取</div>
 <select id="tpCategory" aria-label="图标分类"><option value="">全部图标</option><option>安全设备</option><option>网络设备</option><option>服务与终端</option><option>我的图标</option></select>
 <div id="tpPalette"></div></div>
 <section id="tpDetails" aria-label="链路属性" hidden></section>
 <div id="tpStage">
 <svg id="tpView" aria-label="网络拓扑画布" xmlns="http://www.w3.org/2000/svg"></svg>
 <div id="tpEmpty">从左侧点选或拖入设备，开始绘图</div>
 <div class="tpStatus"><button id="tpCount" title="查看并编辑图中链路"></button><select id="tpZoneList" aria-label="切换区域" hidden></select><span class="grow"></span><button id="tpSave" title="立即保存"></button></div>
 </div></div>
 <div id="tpInspector"></div></section>
 <dialog id="tpCandidates" aria-label="导入图标"></dialog>
<input type="file" id="tpImages" accept=".png,.jpg,.jpeg,.svg,.webp,.gif,.bmp,.ico,.ppt,.pptx" multiple hidden>
 <input type="file" id="tpFile" accept=".json" hidden>`;
  const view = $("#tpView"),
    stage = $("#tpStage"),
    panel = $("#tpInspector"),
    details = $("#tpDetails"),
    palette = $("#tpPalette"),
    category = $("#tpCategory"),
    chooser = $("#tpCandidates"),
    maps = $("#tpMaps"),
    saveButton = $("#tpSave");
  function persist() {
    const r = ++revision;
    saveButton.textContent = "保存中…";
    pending = pending
      .then(async () => {
        if (r !== revision) return;
        const copy = snapshot(data);
        if (new Blob([copy]).size > fileLimit)
          throw Error("本机图纸和图标合计超过 15 MB，请导出备份后精简");
        await api("/topology?op=save", JSON.parse(copy));
        if (r === revision) saveButton.textContent = "✓ 已保存";
      })
      .catch((e) => {
        saveButton.textContent = "未保存 · 重试";
        toast(e.message);
      });
  }
  function chooseMap() {
    maps.innerHTML = data.maps.map((m, i) => opt(i, m.name)).join("");
    maps.value = String(data.current);
  }
  function library() {
    items = new Map([...builtins, ...data.icons].map((x) => [x.id, x]));
    const grid = (icons) =>
      `<div class="tpGrid">${icons.map((it) => `<div><button draggable="true" data-add="${it.id}" title="${esc(it.name)}"><svg viewBox="0 0 72 60">${glyph(it)}</svg><span>${esc(it.name)}</span></button>${it.png ? `<button data-remove="${it.id}" title="移除自定义图标">×</button>` : ""}</div>`).join("")}</div>`;
    const sections = [
      ["我的图标", data.icons],
      ...["网络设备", "安全设备", "服务与终端"].map((k) => [
        k,
        builtins.filter((it) => it.group === k),
      ]),
    ];
    palette.innerHTML =
      sections
        .filter(
          ([title, icons]) =>
            icons.length && (!category.value || title === category.value),
        )
        .map(
          ([title, icons]) =>
            `<small>${title} · ${icons.length}</small>` + grid(icons),
        )
        .join("") || "<small>点击上方「导入」添加图标</small>";
  }
  category.onchange = () => {
    library();
    palette.scrollTop = 0;
  };
  function point(x, y) {
    const r = view.getBoundingClientRect();
    return { x: (x - r.left - ox) / zoom, y: (y - r.top - oy) / zoom };
  }
  function paint() {
    const w = view.clientWidth,
      h = view.clientHeight;
    if (!w || !h) return;
    view.setAttribute(
      "viewBox",
      [-ox / zoom, -oy / zoom, w / zoom, h / zoom].join(" "),
    );
    view.innerHTML =
      artwork(doc, items, selection) +
      (mode === "zone" ? '<g id="tpBox" pointer-events="none"></g>' : "");
    if (mode === "zone" && selection.shape === "polygon") drawDraft();
    stage.style.backgroundPosition = `${ox}px ${oy}px`;
    const step = 20 * zoom * (zoom < 0.6 ? 3 : 1);
    stage.style.backgroundSize = `${step}px ${step}px`;
    $("#tpEmpty").hidden = !!doc.nodes.length;
    $("#tpCount").textContent =
      `${doc.nodes.length} 台设备　${doc.links.length} 条链路`;
    $("#tpCount").disabled = !doc.links.length;
    $("#tpScale").textContent = Math.round(zoom * 100) + "%";
    $("#tpMove").classList.toggle("on", mode === "move");
    $("#tpLink").classList.toggle("on", mode === "link");
    stage.classList.toggle("linking", mode === "link");
    stage.classList.toggle("zoning", mode === "zone");
    $("#tpZone").classList.toggle("on", mode === "zone");
    updateHistoryButtons();
  }
  function fit() {
    manualView = false;
    const w = view.clientWidth,
      h = view.clientHeight;
    const b = doc.nodes.length ? bounds(doc) : { left: 0, top: 0, w: 0, h: 0 };
    zoom = doc.nodes.length ? Math.min(1.6, (w - 20) / b.w, (h - 50) / b.h) : 1;
    ox = w / 2 - (b.left + b.w / 2) * zoom;
    oy = (h - 30) / 2 - (b.top + b.h / 2) * zoom;
    paint();
  }
  function scale(z, x = view.clientWidth / 2, y = view.clientHeight / 2) {
    manualView = true;
    z = Math.max(0.002, Math.min(4, z));
    ox = x - ((x - ox) * z) / zoom;
    oy = y - ((y - oy) * z) / zoom;
    zoom = z;
    paint();
  }
  function set(sel = {}, tool = "move") {
    selection = sel;
    mode = tool;
    paint();
    inspect();
  }
  function record() {
    clearTimeout(typingTimer);
    const next = snapshot(doc);
    if (savedDoc === next) return;
    undo.push(savedDoc);
    if (undo.length > 60) undo.shift();
    savedDoc = next;
    redo = [];
    persist();
  }
  function updateHistoryButtons() {
    $("#tpUndo").disabled = !(selection.past || undo).length;
    $("#tpRedo").disabled = !(selection.future || redo).length;
  }
  function draftCopy() {
    const { points, closed, vertex } = selection;
    return snapshot({ points, closed, vertex });
  }
  function rememberDraft(before) {
    const after = draftCopy();
    if (before === after) return;
    selection.past.push(before);
    if (selection.past.length > 150) selection.past.shift();
    selection.future = [];
    updateHistoryButtons();
  }
  function history(from, to) {
    if (selection.past) {
      const d = selection;
      const [src, dest] =
        from === undo ? [d.past, d.future] : [d.future, d.past];
      if (!src.length) return;
      dest.push(draftCopy());
      Object.assign(d, JSON.parse(src.pop()));
      drawDraft();
      updateHistoryButtons();
      return;
    }
    record();
    if (!from.length) return;
    to.push(savedDoc);
    savedDoc = from.pop();
    data.maps[data.current] = doc = JSON.parse(savedDoc);
    chooseMap();
    set();
    persist();
  }
  const edgeName = (l) =>
    endpointName(l, "A", doc.nodes) + " ↔ " + endpointName(l, "B", doc.nodes);
  function linkEditor(l) {
    const field = (key, title, hint) =>
      `<label>${title}<input id="tp-${key}" maxlength="${linkLimits[key]}" value="${esc(l[key])}" placeholder="${hint}" autocomplete="off"></label>`;
    const endpoint = (side, node) => `<div class="tpEnd">
      <div class="tpEndHead"><b>${side}</b><input id="tp-alias${side}" aria-label="${side} 端名称" title="${esc(node.name)} · 留空沿用设备名称" placeholder="${esc(node.name)}" value="${esc(l["alias" + side])}" maxlength="${linkLimits["alias" + side]}"></div>
      <div class="tpAddr">${field("port" + side, "接口名称", "GE0/0/1")}${field("ip" + side, "IP / 前缀", side === "A" ? "10.0.1.1/30" : "10.0.1.2/30")}</div>
      <input id="tp-endText${side}" class="tpExtra" aria-label="${side} 端自定义内容" placeholder="${side} 端自定义内容，如线路编号" maxlength="${linkLimits["endText" + side]}" value="${esc(l["endText" + side])}">
    </div>`;
    details.innerHTML = `<div class="tpDetailHeading"><b>${I("cable", 17)} 链路属性</b>${button("Done", "完成", "check", "text")}</div>
    <div class="tpFields">
      <select aria-label="切换链路" id="tpEdgeList">${doc.links.map((edge, i) => opt(i, `${i + 1}. ${edgeName(edge)}`)).join("")}</select>
      <div class="tpMiddle"><label>中间显示<select id="tpDisplay">${Object.entries(
        linkViews,
      )
        .map(([k, v]) => opt(k, v))
        .join("")}</select></label>
      ${field("centerText", "中间自定义内容", "输入即可替换标注")}</div>
      ${endpoint("A", doc.nodes[l.a])}
      ${endpoint("B", doc.nodes[l.b])}
      <div class="tpEndOptions"><label><input type="checkbox" id="tpShowEnds"> 显示两端标注</label>${button("ResetEnds", "恢复自动位置", "", "text")}</div>
      ${field("purpose", "链路用途", "如办公网出口、主备心跳")}
      <div class="tpPair">${field("bandwidth", "带宽", "10 Gbps")}${field("vlan", "VLAN", "100, 200")}</div>
      ${field("notes", "备注", "如运营商、线路编号、机柜位置")}
    </div>`;
    $("#tpEdgeList").value = String(selection.edge);
    $("#tpEdgeList").onchange = (e) => set({ edge: Number(e.target.value) });
    $("#tpShowEnds").checked = showEnds(l);
    $("#tpShowEnds").onchange = (e) => {
      l.showEnds = e.target.checked;
      record();
      paint();
    };
    action("ResetEnds", () => {
      delete l.offsetA;
      delete l.offsetB;
      record();
      paint();
    });
    $("#tpDisplay").value = l.useCenter ? "custom" : l.display || "summary";
    $("#tpDisplay").onchange = (e) => {
      l.showEnds = showEnds(l);
      l.useCenter = e.target.value === "custom";
      if (l.useCenter) $("#tp-centerText").focus();
      else l.display = e.target.value;
      record();
      paint();
    };
    action("Done", () => set());
  }

  const zoneColors = [
    "#188579",
    "#3477d3",
    "#dd7826",
    "#8057c7",
    "#cc4664",
    "#498032",
    "#0e90b1",
    "#586881",
  ];

  const shapeIcons = {
    round: '<rect x="2" y="3" width="20" height="14" rx="5"/>',
    rect: '<rect x="2" y="3" width="20" height="14"/>',
    ellipse: '<ellipse cx="12" cy="10" rx="10" ry="7"/>',
    polygon: '<path d="M2 4 L13 2 L13 9 L22 9 L20 18 L3 16Z"/>',
  };
  function shapeButtons(current) {
    return `<div class="tpShapes">${Object.entries(shapeNames)
      .map(
        ([id, name]) =>
          `<button data-shape="${id}" aria-pressed="${id === current}"><svg width="22" height="18" viewBox="0 0 24 20" stroke="currentColor" fill="none" stroke-width="1.6" stroke-linejoin="round">${shapeIcons[id]}</svg>${name}</button>`,
      )
      .join("")}</div>`;
  }
  function startZone(shape = "round", replace, edit = false) {
    const draft = { shape, replace, points: [], closed: edit, vertex: -1 };
    if (shape === "polygon") {
      draft.past = [];
      draft.future = [];
      draft.draftZone = replace;
      if (edit) {
        const seed = doc.zones[replace].points || zoneCorners(doc, replace);
        draft.points = seed.map((p) => ({
          x: Math.min(100000, Math.max(-100000, p.x)),
          y: Math.min(100000, Math.max(-100000, p.y)),
        }));
      }
    }
    set(draft, "zone");
  }
  function draftPanel() {
    const { shape, replace } = selection;
    const custom = shape === "polygon";
    details.innerHTML = `<div class="tpDetailHeading"><b>${replace === undefined ? "创建区域" : "调整区域"}</b>${button("Cancel", "取消", "x", "text")}</div>
    <div class="tpFields tpZoneFields">
    <label>区域形状</label>${shapeButtons(shape)}
    ${
      custom
        ? `<p id="tpDrawHint"></p><div id="tpDraftCount"></div>
      ${button("FinishShape", "完成绘制", "check", "primary")}
      ${button("DropVertex", "删除顶点", "", "")}
      ${button("RestartShape", "重新绘制", "rotate-ccw", "text")}`
        : '<p id="tpDrawHint">拖动鼠标，圈住设备图标的中心。松开后，区域会自动包围选中的设备。</p>'
    }
    </div>`;
    panel.innerHTML = `<b id="tpPicked">${replace === undefined ? "创建区域" : "重新框选区域"}</b><span class="grow">${custom ? "逐点绘制边界，按 Enter 完成，Esc 取消" : "拖动鼠标框选设备中心，松开完成分区"}</span>`;
    action("Cancel", cancelZone);
    for (const btn of details.querySelectorAll("[data-shape]")) {
      btn.onclick = () => {
        const kind = btn.dataset.shape;
        if (kind !== shape) startZone(kind, replace);
      };
    }
    if (!custom) return;
    action("FinishShape", savePolygon);
    action("DropVertex", deleteVertex);
    action("RestartShape", () => {
      const before = draftCopy();
      Object.assign(selection, { points: [], closed: false, vertex: -1 });
      rememberDraft(before);
      drawDraft();
    });
    drawDraft();
  }
  function draftMembers() {
    const list = [];
    if (selection.points.length >= 3)
      doc.nodes.forEach((n, i) => {
        if (inPolygon(n, selection.points)) list.push(i);
      });
    return list;
  }
  function drawDraft(cursor) {
    const box = $("#tpBox");
    if (!box || !$("#tpDraftCount")) return;
    const { points, vertex, closed, replace } = selection;
    const count = points.length,
      err = polygonError(points);
    let color =
      count >= 3 && err
        ? "#c34149"
        : doc.zones[replace]?.color ||
          zoneColors[doc.zones.length % zoneColors.length];
    if ([1, 3, 5].every((i) => parseInt(color.slice(i, i + 2), 16) > 210))
      color = "#486580";
    const members = draftMembers();
    $("#tpDraftCount").textContent =
      `${count} 个顶点 · ${members.length} 台设备`;
    $("#tpPicked").textContent = `已选 ${members.length} 台设备`;
    $("#tpDrawHint").textContent =
      count >= 3 && err
        ? err
        : closed
          ? "拖动实心点调整边界，点击边上的空心点增加顶点。完成后按新边界更新设备。"
          : "依次点击画布添加顶点。至少画 3 个点，点击起点闭合后可调整边界。";
    $("#tpFinishShape").disabled = !!err || !members.length;
    $("#tpDropVertex").disabled = !count;
    if (!count) {
      box.replaceChildren();
      return;
    }
    const r = 5 / zoom;
    const nodes = members
      .map(
        (i) =>
          `<rect x="${doc.nodes[i].x - 44}" y="${doc.nodes[i].y - 35}" width="88" height="70" rx="12" stroke="${color}" fill="none" stroke-width="${1.6 / zoom}"/>`,
      )
      .join("");
    const outline = `<polygon points="${pointList(points)}" fill="${color}" fill-opacity=".10" stroke="${color}" stroke-width="${2 / zoom}" ${closed ? "" : 'stroke-dasharray="7 4"'}/>`;
    const guide =
      !closed && cursor
        ? `<polyline points="${pointList([points[count - 1], cursor, points[0]])}" fill="none" stroke="${color}" stroke-width="${1.5 / zoom}" stroke-dasharray="4 4"/>`
        : "";
    const midpoints =
      closed && count < vertexLimit
        ? points
            .map((p, i) => {
              const q = points[(i + 1) % count];
              if (Math.hypot(q.x - p.x, q.y - p.y) < r * 5) return "";
              return `<circle data-insert="${i}" cx="${(p.x + q.x) / 2}" cy="${(p.y + q.y) / 2}" r="${r * 0.88}" fill="white" stroke="${color}" stroke-width="${1.8 / zoom}"/>`;
            })
            .join("")
        : "";
    const handles = points
      .map(
        (p, i) =>
          `<circle data-vertex="${i}" cx="${p.x}" cy="${p.y}" r="${r * (i === vertex || (!closed && !i) ? 1.35 : 1)}" stroke="white" stroke-width="${1.8 / zoom}" fill="${color}"/>`,
      )
      .join("");
    box.innerHTML = nodes + outline + guide + midpoints + handles;
  }
  function deleteVertex() {
    const d = selection;
    if (!d.points.length) return;
    const before = draftCopy();
    const i = d.vertex < 0 ? d.points.length - 1 : d.vertex;
    d.points.splice(i, 1);
    d.vertex = Math.min(i - 1, d.points.length - 1);
    if (d.points.length < 3) d.closed = false;
    rememberDraft(before);
    drawDraft();
  }
  function savePolygon() {
    const err = polygonError(selection.points);
    if (err) return toast(err);
    const members = draftMembers();
    if (!members.length) return toast("请让轮廓至少围住一台设备的中心");
    finishZone(members);
  }
  function snap(e) {
    const p = point(e.clientX, e.clientY);
    return { x: clip(p.x), y: clip(p.y) };
  }
  function editPolygon(e) {
    const before = draftCopy();
    const d = selection,
      { vertex, insert } = e.target.dataset;
    if (vertex !== undefined) {
      d.vertex = Number(vertex);
      if (!d.vertex && !d.closed && d.points.length >= 3) d.closed = true;
    } else if (insert !== undefined) {
      d.vertex = Number(insert) + 1;
      const p = d.points[d.vertex - 1],
        q = d.points[d.vertex % d.points.length];
      d.points.splice(d.vertex, 0, { x: (p.x + q.x) / 2, y: (p.y + q.y) / 2 });
    } else {
      if (d.closed) return;
      if (d.points.length >= vertexLimit) return toast("最多 128 个顶点");
      d.vertex = d.points.push(snap(e)) - 1;
    }
    drag = {
      edit: true,
      before,
      ox,
      oy,
      x: e.clientX,
      y: e.clientY,
      pointer: e.pointerId,
    };
    view.setPointerCapture(e.pointerId);
    drawDraft();
  }

  function zoneEditor(z) {
    details.innerHTML = `<div class="tpDetailHeading"><b>区域属性</b>${button("Done", "完成", "check", "text")}</div>
    <div class="tpFields tpZoneFields">
      <label>区域名称<input id="tpZoneName" maxlength="32" value="${esc(z.name)}" placeholder="例如 DMZ 区"></label>
      <label>区域形状</label>${shapeButtons(z.shape || "round")}
      ${z.shape === "polygon" ? button("EditShape", "编辑顶点", "zone") : ""}
      <label>区域颜色</label>
      <div class="tpSwatches">${zoneColors.map((color) => `<button type="button" title="${color}" aria-label="${color}" data-swatch="${color}" style="background:${color}"></button>`).join("")}</div>
      <div class="tpColorControls"><input type="color" id="tpZoneColor" aria-label="自定义颜色" title="自定义颜色"><input id="tpZoneHex" aria-label="颜色值" maxlength="7" spellcheck="false"></div>
      <div class="tpMemberHeading">区域设备 · ${z.members.length}</div>
      <div class="tpZoneMembers">${z.members.map((j) => `<button data-member="${j}" title="编辑设备 · ${esc(doc.nodes[j].name)}"><svg viewBox="0 0 72 60">${glyph(items.get(doc.nodes[j].icon))}</svg><span>${esc(doc.nodes[j].name)}</span></button>`).join("")}</div>
      ${button("Redraw", z.shape === "polygon" ? "重新绘制" : "重新框选", "zone")}
    </div>`;
    const picker = $("#tpZoneColor"),
      hex = $("#tpZoneHex");
    function swatches() {
      picker.value = hex.value = z.color;
      for (const el of details.querySelectorAll("[data-swatch]")) {
        el.setAttribute("aria-pressed", String(el.dataset.swatch === z.color));
      }
    }
    function recolor(color, commit) {
      z.color = color.toLowerCase();
      swatches();
      paint();
      if (commit) record();
      else {
        clearTimeout(typingTimer);
        typingTimer = setTimeout(record, 450);
      }
    }
    swatches();
    picker.oninput = () => recolor(picker.value, false);
    picker.onchange = () => recolor(picker.value, true);
    hex.onchange = () => {
      if (/^#?[\da-f]{6}$/i.test(hex.value.trim()))
        recolor("#" + hex.value.trim().replace(/^#/, ""), true);
      else {
        swatches();
        toast("请输入六位十六进制颜色，如 #188579");
      }
    };
    hex.onkeydown = (e) => {
      if (e.key === "Enter") hex.blur();
    };
    $(".tpSwatches").onclick = (e) => {
      const c = e.target.dataset.swatch;
      if (c) recolor(c, true);
    };
    $(".tpZoneMembers").onclick = (e) => {
      const btn = e.target.closest("[data-member]");
      if (btn) set({ node: Number(btn.dataset.member) });
    };
    for (const btn of details.querySelectorAll("[data-shape]")) {
      btn.onclick = () => {
        const kind = btn.dataset.shape;
        if (kind === "polygon") return startZone(kind, selection.zone, true);
        if (kind === (z.shape || "round")) return;
        if (kind === "round") delete z.shape;
        else z.shape = kind;
        delete z.points;
        record();
        set(selection);
        if (!manualView) fit();
      };
    }
    if (z.points)
      action("EditShape", () => startZone("polygon", selection.zone, true));
    action("Redraw", () => startZone(z.shape, selection.zone));
    action("Done", () => set());
  }
  function assignZone(members, target) {
    const selected = new Set(members);
    for (const z of doc.zones)
      z.members = z.members.filter((i) => !selected.has(i));
    if (target) target.members.push(...members);
    doc.zones = doc.zones.filter((z) => z.members.length);
  }
  function finishZone(members) {
    const old = doc.zones[selection.replace];
    if (!members.length) {
      $("#tpPicked").textContent = "请重新框选";
      toast("没有框到设备，请拖动选框覆盖设备中心");
      return;
    }
    const selected = new Set(members);
    const moving = doc.zones
      .filter((z) => z !== old)
      .flatMap((z) => z.members.filter((i) => selected.has(i)));
    if (
      moving.length &&
      !confirm(
        `已选设备中有 ${moving.length} 台属于其他区域。要将它们移入本区域吗？原区域没有设备时将自动移除。`,
      )
    )
      return;
    const z = old || {
      name: "区域 " + (doc.zones.length + 1),
      color: zoneColors[doc.zones.length % zoneColors.length],
      members: [],
    };
    if (!old) doc.zones.push(z);
    if (selection.shape !== "round") z.shape = selection.shape;
    else delete z.shape;
    if (selection.shape === "polygon") z.points = selection.points;
    else delete z.points;
    z.members = [];
    assignZone(members, z);
    record();
    set({ zone: doc.zones.indexOf(z) });
    if (!manualView) fit();
    if (!old) $("#tpZoneName").select();
  }
  function marquee(e) {
    const p = point(e.clientX, e.clientY),
      a = drag.start;
    const x = Math.min(a.x, p.x),
      y = Math.min(a.y, p.y);
    const w = Math.abs(p.x - a.x),
      h = Math.abs(p.y - a.y);
    const members = [];
    doc.nodes.forEach((n, i) => {
      if (selection.shape === "ellipse") {
        if (
          w &&
          h &&
          Math.hypot(((n.x - x) * 2) / w - 1, ((n.y - y) * 2) / h - 1) <= 1
        )
          members.push(i);
      } else if (n.x >= x && n.x <= x + w && n.y >= y && n.y <= y + h)
        members.push(i);
    });
    const box = $("#tpBox");
    box.innerHTML =
      `<${shapeElement({ shape: selection.shape, left: x, top: y, right: x + w, bottom: y + h })} fill="#09887c" fill-opacity=".1" stroke="#078577" stroke-width="${1.6 / zoom}" stroke-dasharray="6 4"/>` +
      members
        .map(
          (i) =>
            `<rect x="${doc.nodes[i].x - 44}" y="${doc.nodes[i].y - 35}" width="88" height="70" rx="12" stroke="#09887c" fill="none" stroke-width="2"/>`,
        )
        .join("");
    $("#tpPicked").textContent = `已选 ${members.length} 台设备`;
    return members;
  }
  function cancelZone() {
    drag = null;
    set(selection.replace === undefined ? {} : { zone: selection.replace });
  }

  function inspect() {
    const n = doc.nodes[selection.node],
      l = doc.links[selection.edge];
    const z = doc.zones[selection.zone];
    const list = $("#tpZoneList");
    list.hidden = !doc.zones.length;
    list.innerHTML =
      opt("", doc.zones.length + " 个区域") +
      doc.zones.map((a, i) => opt(i, a.name)).join("");
    list.value = z ? String(selection.zone) : "";
    list.onchange = () =>
      set(list.value === "" ? {} : { zone: Number(list.value) });
    details.hidden = !l && !z && mode !== "zone";
    details.setAttribute("aria-label", l ? "链路属性" : "区域属性");
    palette.parentElement.hidden = !!l || !!z || mode === "zone";
    stage.parentElement.classList.toggle("tpEditing", !!l);
    if (l) linkEditor(l);
    else if (z) zoneEditor(z);
    else details.replaceChildren();
    const input = (key, title, value, limit) =>
      `<label>${title}<input id="tp${key}" value="${esc(value)}" maxlength="${limit}" placeholder="${title}"></label>`;
    const del = button("Delete", "删除", "", "danger");
    if (mode === "zone") {
      draftPanel();
      return;
    }
    if (mode === "link") {
      panel.innerHTML = `<b>${n ? esc(n.name) + " → 请选择终点设备" : "依次点击起点和终点设备"}</b><span class="grow"></span>${button("Cancel", "结束连线", "x")}`;
      action("Cancel", () => set());
      return;
    }
    if (n) {
      panel.innerHTML = `<label>设备图标<select id="tpType">${[...items.values()].map((it) => opt(it.id, it.name)).join("")}</select></label>${input("Name", "设备名称", n.name, 48)}${input("IP", "IP / 说明", n.ip, 64)}<span class="grow"></span>${button("From", "从此连线", "workflow")}${del}`;
      if (doc.zones.length) {
        $("#tpIP").parentElement.insertAdjacentHTML(
          "afterend",
          `<label>所属区域<select id="tpAssign">${opt("", "未分区")}${doc.zones.map((z, i) => opt(i, z.name)).join("")}</select></label>`,
        );
        const current = doc.zones.findIndex((z) =>
          z.members.includes(selection.node),
        );
        $("#tpAssign").value = current < 0 ? "" : String(current);
        $("#tpAssign").onchange = (e) => {
          assignZone([selection.node], doc.zones[e.target.value]);
          record();
          set(selection);
        };
      }
      $("#tpType").value = n.icon;
      $("#tpType").onchange = (e) => {
        n.icon = e.target.value;
        record();
        paint();
      };
      action("From", () => set(selection, "link"));
    } else if (z) {
      panel.innerHTML = `<b>${z.members.length} 台设备</b><span class="grow">拖动标题或边框可整体移动，删除区域会保留设备和链路</span>${button("Delete", "删除区域", "", "danger")}`;
    } else if (l) {
      panel.innerHTML = `<span class="tpEndpoints">${esc(edgeName(l))}</span>${input("Label", "链路标注", l.label, 48)}<label>走线<select id="tpRoute"><option value="elbow">折线</option><option value="line">直线</option></select></label><label>颜色<select id="tpColor">${Object.keys(
        colors,
      )
        .map((k, i) => opt(k, ["青绿", "蓝色", "灰色", "橙色", "紫色"][i]))
        .join(
          "",
        )}</select></label><label><input id="tpDash" type="checkbox">虚线</label><span class="grow"></span>${del}`;
      $("#tpRoute").value = l.elbow ? "elbow" : "line";
      $("#tpColor").value = l.color;
      $("#tpDash").checked = l.dashed;
      for (const id of ["Route", "Color", "Dash"])
        $("#tp" + id).onchange = () => {
          l.color = $("#tpColor").value;
          l.elbow = $("#tpRoute").value === "elbow";
          l.dashed = $("#tpDash").checked;
          record();
          paint();
        };
    } else {
      panel.innerHTML = `${input("Title", "图纸名称", doc.name, 36)}<small class="grow">拖动设备调整位置，拖动空白处平移。点击设备或链路可编辑。</small>${button("Remove", "删除图纸", "", "text")}`;
      action("Remove", () => {
        if (
          !confirm("确定删除图纸「" + doc.name + "」及其中的所有设备和链路？")
        )
          return;
        data.maps.splice(data.current, 1);
        if (!data.maps.length) data.maps.push(blank("新建拓扑"));
        switchMap(0);
      });
    }
    if (n || l || z) action("Delete", remove);
    const obj = n || l || z || doc;
    for (const [key, prop] of [
      ["ZoneName", "name"],
      ["Title", "name"],
      ["Name", "name"],
      ["IP", "ip"],
      ["Label", "label"],
      ...Object.keys(linkLimits).map((k) => ["-" + k, k]),
    ]) {
      const field = $("#tp" + key);
      if (!field) continue;
      field.oninput = () => {
        obj[prop] = field.value.replace(/[\u0000-\u001f]/g, "");
        if (prop === "aliasA" || prop === "aliasB") {
          const name = edgeName(l);
          $(".tpEndpoints").textContent = name;
          $("#tpEdgeList").options[selection.edge].textContent =
            `${selection.edge + 1}. ${name}`;
        }
        if (prop === "centerText") {
          l.showEnds = showEnds(l);
          l.useCenter = !!field.value.trim();
          $("#tpDisplay").value = l.useCenter
            ? "custom"
            : l.display || "summary";
        }
        clearTimeout(typingTimer);
        typingTimer = setTimeout(persist, 450);
        paint();
        if (obj === doc) chooseMap();
      };
      field.onchange = () => {
        if (prop === "name" && !field.value.trim())
          obj.name = field.value = n
            ? "未命名设备"
            : z
              ? "未命名区域"
              : "未命名拓扑";
        if (z) list.options[selection.zone + 1].textContent = z.name;
        if (obj === doc) chooseMap();
        record();
        paint();
      };
      field.onkeydown = (e) => {
        if (!e.isComposing && e.key === "Enter") field.blur();
      };
    }
  }
  function remove() {
    const { node, edge, zone } = selection;
    if (node !== undefined) {
      assignZone([node]);
      for (const z of doc.zones)
        z.members = z.members.map((i) => (i > node ? i - 1 : i));
      doc.nodes.splice(node, 1);
      doc.links = doc.links.filter((l) => l.a !== node && l.b !== node);
      for (const l of doc.links) {
        if (l.a > node) l.a--;
        if (l.b > node) l.b--;
      }
    } else if (zone !== undefined) doc.zones.splice(zone, 1);
    else if (edge !== undefined) doc.links.splice(edge, 1);
    else return;
    record();
    set();
  }
  function add(id, where) {
    if (!items.has(id)) return;
    if (doc.nodes.length >= 500) return toast("每张图纸最多 500 台设备");
    const c = where || {
      x: (view.clientWidth / 2 - ox) / zoom,
      y: ((view.clientHeight - 30) / 2 - oy) / zoom,
    };
    let x = clip(c.x),
      y = clip(c.y);
    if (!where) {
      for (
        let i = 1;
        i <= 500 &&
        doc.nodes.some(
          (n) => Math.abs(n.x - x) < 120 && Math.abs(n.y - y) < 115,
        );
        i++
      ) {
        const r = Math.ceil(Math.sqrt(i)),
          a = i * 2.4;
        x = clip(c.x + r * 90 * Math.cos(a));
        y = clip(c.y + r * 85 * Math.sin(a));
      }
    }
    const name = items.get(id).name;
    doc.nodes.push({ icon: id, name, ip: "", x, y });
    if (
      x * zoom + ox < 45 ||
      x * zoom + ox > view.clientWidth - 45 ||
      y * zoom + oy < 40 ||
      y * zoom + oy > view.clientHeight - 80
    )
      fit();
    record();
    set({ node: doc.nodes.length - 1 });
  }
  function connect(i) {
    const a = selection.node;
    if (a === undefined) return set({ node: i }, "link");
    if (a === i) return set({}, "link");
    const found = doc.links.findIndex(
      (l) => (l.a === a && l.b === i) || (l.a === i && l.b === a),
    );
    if (found >= 0) return set({ edge: found });
    if (doc.links.length >= 1000) return toast("每张图纸最多 1000 条链路");
    doc.links.push({
      a,
      b: i,
      label: "",
      elbow: true,
      color: "teal",
      dashed: false,
    });
    record();
    set({ edge: doc.links.length - 1 });
  }
  function switchMap(index) {
    data.current = index;
    doc = data.maps[index];
    undo = [];
    redo = [];
    savedDoc = snapshot(doc);
    chooseMap();
    set();
    fit();
    persist();
  }
  maps.onchange = () => switchMap(Number(maps.value));
  action("Save", persist);
  action("Count", () => set({ edge: selection.edge ?? 0 }));
  action("New", () => {
    if (data.maps.length >= 100) return toast("最多保存 100 张图纸");
    data.maps.push(blank("新建拓扑 " + (data.maps.length + 1)));
    switchMap(data.maps.length - 1);
    $("#tpTitle").select();
  });
  action("Move", () => set());
  action("Zone", () => {
    if (!doc.nodes.length) return toast("请先添加设备，再框选区域");
    if (mode === "zone") return cancelZone();
    startZone();
  });
  action("Link", () => set({}, "link"));
  action("Fit", fit);
  action("Minus", () => scale(zoom / 1.2));
  action("Plus", () => scale(zoom * 1.2));
  action("Scale", () => scale(1));
  action("Undo", () => history(undo, redo));
  action("Redo", () => history(redo, undo));

  palette.onclick = (e) => {
    const id = e.target.closest("[data-add]")?.dataset.add;
    if (id) return add(id);
    const key = e.target.closest("[data-remove]")?.dataset.remove;
    if (!key) return;
    if (data.maps.some((m) => m.nodes.some((n) => n.icon === key)))
      return toast("图纸中仍有设备使用此图标，请先更换设备图标");
    if (!confirm("从本机图标库移除此图标？删除后将清除当前图纸的撤销历史。"))
      return;
    data.icons = data.icons.filter((item) => item.id !== key);
    undo = [];
    redo = [];
    library();
    set();
    persist();
  };
  palette.ondragstart = (e) => {
    const button = e.target.closest("[data-add]");
    if (!button) return;
    e.dataTransfer.setData("application/x-netdesk-icon", button.dataset.add);
    e.dataTransfer.effectAllowed = "copy";
  };
  stage.ondragover = (e) => {
    e.preventDefault();
    e.dataTransfer.dropEffect = "copy";
  };
  const showImportError = (err) => {
    if (active) toast(err.message);
  };
  stage.ondrop = (e) => {
    e.preventDefault();
    const id = e.dataTransfer.getData("application/x-netdesk-icon");
    if (id) add(id, point(e.clientX, e.clientY));
    else if (e.dataTransfer.files.length)
      importIcons([...e.dataTransfer.files]).catch(showImportError);
  };
  view.onpointerdown = (e) => {
    if (e.button !== 0 || drag) return;
    const node = e.target.closest("[data-node]"),
      edge = e.target.closest("[data-edge]");
    if (
      panel.contains(document.activeElement) ||
      details.contains(document.activeElement)
    )
      document.activeElement.blur();
    if (mode === "link" && node) return connect(Number(node.dataset.node));
    if (mode === "zone") {
      if (selection.shape === "polygon") return editPolygon(e);
      drag = {
        start: point(e.clientX, e.clientY),
        ox,
        oy,
        pointer: e.pointerId,
      };
      view.setPointerCapture(e.pointerId);
      return;
    }
    const zone = e.target.closest("[data-zone]");
    if (zone && mode === "move") {
      const i = Number(zone.dataset.zone);
      const group = doc.zones[i].members.map((j) => ({
        n: doc.nodes[j],
        x: doc.nodes[j].x,
        y: doc.nodes[j].y,
      }));
      for (const p of doc.zones[i].points || [])
        group.push({ n: p, x: p.x, y: p.y });
      drag = { group, x: e.clientX, y: e.clientY, ox, oy };
      view.setPointerCapture(e.pointerId);
      set({ zone: i });
      return;
    }
    const tag = e.target.closest("[data-end]");
    if (tag && mode === "move") {
      const { end, link, x, y } = tag.dataset;
      drag = {
        x: e.clientX,
        y: e.clientY,
        ox,
        oy,
        tag: end,
        index: Number(link),
        x0: Number(x),
        y0: Number(y),
      };
      view.setPointerCapture(e.pointerId);
      return;
    }
    if (edge && mode === "move") {
      const center = e.target.closest("[data-center]");
      set({ edge: Number(edge.dataset.edge) });
      if (center) {
        e.preventDefault();
        $("#tp-centerText").focus();
        $("#tp-centerText").select();
      }
      return;
    }
    const i = node ? Number(node.dataset.node) : undefined,
      n = doc.nodes[i];
    drag = { x: e.clientX, y: e.clientY, ox, oy, n, x0: n?.x, y0: n?.y };
    view.setPointerCapture(e.pointerId);
    if (mode === "move") set(n ? { node: i } : {});
  };
  view.onpointermove = (e) => {
    if (mode === "zone" && selection.shape === "polygon") {
      if (!drag) {
        if (!selection.closed && selection.points.length) drawDraft(snap(e));
        return;
      }
      if (
        drag.edit &&
        drag.pointer === e.pointerId &&
        Math.hypot(e.clientX - drag.x, e.clientY - drag.y) > 2
      ) {
        selection.points[selection.vertex] = snap(e);
        drawDraft();
      }
      return;
    }
    if (!drag) return;
    if (drag.start) {
      if (drag.pointer === e.pointerId) marquee(e);
      return;
    }
    const dx = e.clientX - drag.x,
      dy = e.clientY - drag.y;
    if (drag.group) {
      if (!drag.moved && Math.hypot(dx, dy) < 3) return;
      drag.moved = true;
      const offset = (key, delta) => {
        const values = drag.group.map((p) => p[key]);
        return Math.max(
          -100000 - Math.min(...values),
          Math.min(
            100000 - Math.max(...values),
            Math.round(delta / zoom / 5) * 5,
          ),
        );
      };
      const x = offset("x", dx),
        y = offset("y", dy);
      for (const p of drag.group) {
        p.n.x = p.x + x;
        p.n.y = p.y + y;
      }
    } else if (drag.tag) {
      if (!drag.moved && Math.hypot(dx, dy) < 3) return;
      drag.moved = true;
      doc.links[drag.index]["offset" + drag.tag] = {
        x: clip(drag.x0 + dx / zoom),
        y: clip(drag.y0 + dy / zoom),
      };
    } else if (drag.n) {
      drag.n.x = clip(drag.x0 + dx / zoom);
      drag.n.y = clip(drag.y0 + dy / zoom);
    } else {
      manualView = true;
      ox = drag.ox + dx;
      oy = drag.oy + dy;
    }
    paint();
  };
  view.onpointerup = (e) => {
    if (drag?.edit && drag.pointer === e.pointerId) {
      rememberDraft(drag.before);
      drag = null;
      return;
    }
    if (!drag?.start || drag.pointer !== e.pointerId) return;
    const members = marquee(e);
    drag = null;
    $("#tpBox").replaceChildren();
    finishZone(members);
  };
  view.onlostpointercapture = () => {
    if (drag?.start && active) return cancelZone();
    if (active && drag?.edit && selection.past) {
      Object.assign(selection, JSON.parse(drag.before));
      drawDraft();
    }
    if (active && drag?.tag && !drag.moved) {
      set({ edge: drag.index });
      $("#tp-endText" + drag.tag).select();
    }
    if (active && drag?.n && (drag.n.x !== drag.x0 || drag.n.y !== drag.y0)) {
      const region = doc.zones.find(
        (z) => z.points && z.members.includes(selection.node),
      );
      if (region && !inPolygon(drag.n, region.points))
        toast("设备已移出自定义边界，所属区域未变。可编辑顶点或更改设备归属。");
    }
    if (active && (drag?.n || drag?.moved)) {
      record();
      paint();
    }
    drag = null;
  };
  on(
    view,
    "wheel",
    (e) => {
      if (drag) return;
      e.preventDefault();
      const r = view.getBoundingClientRect();
      scale(
        zoom * Math.exp(Math.max(-0.4, Math.min(0.4, -e.deltaY * 0.003))),
        e.clientX - r.left,
        e.clientY - r.top,
      );
    },
    { passive: false },
  );
  on(document, "keydown", (e) => {
    if (mode === "zone" && e.key === "Escape" && !chooser.open)
      return cancelZone();
    if (
      chooser.open ||
      drag ||
      e.isComposing ||
      e.target.closest("input,textarea,select")
    )
      return;
    if (mode === "zone" && selection.shape === "polygon") {
      if (
        ["Backspace", "Delete", "Enter"].includes(e.key) ||
        ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "z")
      ) {
        e.preventDefault();
        if (e.key === "Enter") savePolygon();
        else if (e.key.toLowerCase() === "z") {
          if (e.shiftKey) history(redo, undo);
          else history(undo, redo);
        } else deleteVertex();
      }
      return;
    }
    if (e.key === "Escape") set();
    if (e.key === "Backspace" || e.key === "Delete") {
      e.preventDefault();
      if (mode === "move") remove();
    }
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "z") {
      e.preventDefault();
      if (e.shiftKey) history(redo, undo);
      else history(undo, redo);
    }
  });
  const images = $("#tpImages"),
    file = $("#tpFile");
  action("Import", () => images.click());
  action("Open", () => file.click());
  function insertIcons(icons) {
    if (!active || !icons.length) return;
    const next = [...data.icons, ...icons];
    if (next.length > 100 || !inLimit({ ...data, icons: next }))
      throw Error("图标库容量不足，请减少图片数量");
    data.icons = next;
    category.value = "";
    library();
    palette.scrollTop = 0;
    set();
    persist();
    toast(`已将 ${icons.length} 个图标加入「我的图标」`);
  }

  let extraction;
  function closeChooser() {
    extraction?.abort();
    extraction = null;
    chooser.onchange = null;
    chooser.close();
    chooser.replaceChildren();
  }
  chooser.oncancel = closeChooser;
  async function importIcons(files) {
    if (extraction || !files.length) return;
    if (data.icons.length >= 100)
      throw Error("图标库已满，请先移除不再使用的自定义图标");
    const isDeck = (f) => /\.pptx?$/i.test(f.name);
    if (!files.some(isDeck)) {
      if (data.icons.length + files.length > 100)
        throw Error("本机图标库最多 100 个自定义图标");
      const icons = [];
      for (const f of files) icons.push(await asIcon(f));
      insertIcons(icons);
      return;
    }
    extraction = new AbortController();
    const { signal } = extraction;
    chooser.innerHTML = `<div class="tpPickHeader"><h2>识别演示文稿中的图标</h2>${button("ClosePick", "取消", "x", "text")}</div><p class="note">正在本机提取图片与图形…</p>`;
    action("ClosePick", closeChooser);
    chooser.showModal();
    const report = { duplicates: 0, skipped: 0 },
      rows = [],
      errors = [];
    const seen = new Set(data.icons.map((it) => it.png));
    function add(icon, source, recommended) {
      if (seen.has(icon.png)) {
        report.duplicates++;
        return;
      }
      if (rows.length >= 300) {
        report.skipped++;
        return;
      }
      seen.add(icon.png);
      rows.push({ icon, source, recommended });
    }
    for (const f of files) {
      if (signal.aborted || !active) return;
      try {
        if (isDeck(f)) await readPowerPoint(f, signal, add, report);
        else add(await asIcon(f), "图片文件", true);
      } catch (err) {
        errors.push(f.name + " · " + err.message);
      }
    }
    if (!active || signal.aborted) return;
    const legacy = files.some((f) => /\.ppt$/i.test(f.name));
    const capacity = 100 - data.icons.length;
    rows.sort((a, b) => Number(b.recommended) - Number(a.recommended));
    let n = 0;
    chooser.innerHTML = `<div class="tpPickHeader"><h2>识别到 ${rows.length} 个候选图标</h2>${button("ClosePick", "关闭", "x", "text")}</div>
    <p class="note">${rows.length ? "已按尺寸和图形类型预选。点击图片可切换选择，点击名称可修改。" : "未发现可新增的图标。请检查图片是否已导入，或将复杂图形另存为 PNG 或 SVG。"}${report.duplicates ? ` 已去重 ${report.duplicates} 项。` : ""}${report.skipped ? ` 已跳过 ${report.skipped} 个不支持或超限的对象。` : ""}</p>
    ${legacy ? '<p class="note">旧版 PPT 仅提取内嵌位图。如需识别组合图形，请先另存为 PPTX。</p>' : ""}
    ${errors.length ? `<p class="tpPickError">${esc(errors.join(" · "))}</p>` : ""}
    ${
      rows.length
        ? `<div class="tpPickGrid">${rows.map(({ icon, source, recommended }, i) => `<div class="tpCandidate"><label><input type="checkbox" ${recommended && n++ < capacity ? "checked" : ""}><img src="${icon.png}" alt=""><small>${esc(source)}</small></label><input aria-label="图标名称 ${i + 1}" maxlength="32" value="${esc(icon.name)}"></div>`).join("")}</div>
    <div class="tpPickActions">${button("PickAll", "全选", "", "text")}${button("PickNone", "清空选择", "", "text")}<small id="tpPickNote" class="grow"></small>${button("PickAdd", "加入我的图标", "plus", "primary")}</div>`
        : ""
    }`;
    action("ClosePick", closeChooser);
    if (!rows.length) return;
    const checks = [...chooser.querySelectorAll('[type="checkbox"]')];
    const names = chooser.querySelectorAll(".tpCandidate > input");
    function count() {
      const selected = checks.filter((c) => c.checked).length;
      $("#tpPickNote").textContent =
        `已选 ${selected} 个 · 可添加 ${capacity} 个`;
      $("#tpPickAdd").disabled = !selected || selected > capacity;
    }
    chooser.onchange = count;
    action("PickAll", () => {
      checks.forEach((c) => (c.checked = true));
      count();
    });
    action("PickNone", () => {
      checks.forEach((c) => (c.checked = false));
      count();
    });
    action("PickAdd", () => {
      const selected = [];
      checks.forEach((c, i) => {
        if (c.checked)
          selected.push({
            ...rows[i].icon,
            name:
              names[i].value.replace(/[\u0000-\u001f]/g, "").trim() ||
              rows[i].icon.name,
          });
      });
      try {
        insertIcons(selected);
        closeChooser();
      } catch (e) {
        $("#tpPickNote").textContent = e.message;
      }
    });
    count();
  }

  images.onchange = () => {
    const files = [...images.files];
    images.value = "";
    if (files.length) importIcons(files).catch(showImportError);
  };
  file.onchange = () => openMap().catch(showImportError);
  async function openMap() {
    const f = file.files[0];
    file.value = "";
    if (!f) return;
    if (f.size > fileLimit || data.maps.length >= 100)
      throw Error("图纸文件须小于 15 MB，本机最多 100 张图纸");
    let incoming;
    try {
      incoming = workspace(JSON.parse(await f.text()));
      for (const it of incoming.icons) {
        const img = new Image();
        img.src = it.png;
        await img.decode();
      }
    } catch {
      throw Error("无法读取图纸，请选择 NetDesk 导出的 JSON 文件");
    }
    if (!active) return;
    const m = incoming.maps[incoming.current],
      icons = data.icons.slice();
    const remap = new Map();
    for (const icon of incoming.icons) {
      const existing = icons.find((it) => it.png === icon.png);
      if (existing) {
        remap.set(icon.id, existing.id);
        continue;
      }
      const id = "u" + crypto.randomUUID().replaceAll("-", "");
      remap.set(icon.id, id);
      icons.push({ ...icon, id });
    }
    for (const n of m.nodes) n.icon = remap.get(n.icon) || n.icon;
    if (data.maps.some((d) => d.name === m.name))
      m.name = m.name.slice(0, 31) + " · 副本";
    if (
      icons.length > 100 ||
      !inLimit({ ...data, icons, maps: [...data.maps, m] })
    )
      throw Error("图纸或自定义图标超出本机容量");
    data.icons = icons;
    data.maps.push(m);
    library();
    switchMap(data.maps.length - 1);
  }
  const filename = () =>
    "拓扑-" +
    Array.from(doc.name.replace(/[\\/:*?"<>|]/g, "_"))
      .slice(0, 28)
      .join("");
  action(
    "JSON",
    busy($("#tpJSON"), async () => {
      const icons = data.icons.filter((it) =>
        doc.nodes.some((n) => n.icon === it.id),
      );
      const text = JSON.stringify({
        version: 1,
        icons,
        maps: [doc],
        current: 0,
      });
      await save(
        new Blob([text], { type: "application/json" }),
        filename() + ".json",
      );
    }),
  );
  action(
    "PNG",
    busy($("#tpPNG"), async () => {
      const name = filename() + ".png";
      await save(await pngFile(doc, items), name);
    }),
  );
  library();
  chooseMap();
  set();
  fit();
  saveButton.textContent = "本机保存";
  // Keep a manual zoom when switching panels. While dragging keep the
  // pointer anchored to the same place in the drawing.
  let lastWidth = view.clientWidth,
    lastHeight = view.clientHeight;
  const resize = new ResizeObserver(() => {
    const w = view.clientWidth,
      h = view.clientHeight;
    if (w === lastWidth && h === lastHeight) return;
    if (drag) {
      ox += w - lastWidth;
      drag.ox += w - lastWidth;
      paint();
    } else if (manualView) {
      ox += (w - lastWidth) / 2;
      oy += (h - lastHeight) / 2;
      paint();
    } else fit();
    lastWidth = w;
    lastHeight = h;
  });
  resize.observe(stage);
  return () => {
    active = false;
    if (extraction) closeChooser();
    listeners.abort();
    resize.disconnect();
    record();
  };
}
