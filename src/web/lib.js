const key = location.hash.slice(1);
export const $ = (s) => document.querySelector(s);
export const esc = (v) =>
  String(v ?? "").replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ],
  );
let timer;
export function toast(message) {
  const t = $("#toast");
  t.textContent = message;
  t.hidden = false;
  clearTimeout(timer);
  timer = setTimeout(() => (t.hidden = true), 5400);
}
const runs = new WeakMap();
export function speedController() {
  const c = new AbortController();
  const id = crypto.getRandomValues(new Uint32Array(4)).join("-");
  runs.set(c.signal, id);
  c.signal.addEventListener(
    "abort",
    () => {
      api("/stop-speed", { ID: id }).catch(() => {});
    },
    { once: true },
  );
  return c;
}
export async function post(path, data = {}, signal) {
  const binary = data instanceof Blob;
  const r = await fetch(path, {
    method: "POST",
    body: binary ? data : JSON.stringify(data),
    headers: {
      "Content-Type": binary ? "application/octet-stream" : "application/json",
      "X-NetDesk": key,
      ...(runs.has(signal) ? { "X-Speed-Run": runs.get(signal) } : {}),
    },
    signal,
  });
  if (!r.ok) throw Error((await r.text()).slice(0, 500) || "操作未完成");
  return r;
}
export async function api(path, data = {}, signal) {
  return (await post(path, data, signal)).json();
}
export async function save(blob, name) {
  const p = await api("/save?name=" + encodeURIComponent(name), blob);
  toast("文件已保存至 " + p);
  return p;
}
export async function xlsx(rows, name) {
  return save(
    await (
      await post(
        "/inventory?op=export",
        rows.map((row) => row.map((v) => String(v ?? ""))),
      )
    ).blob(),
    name + ".xlsx",
  );
}
export const opt = (v, name = v) =>
  `<option value="${esc(v)}">${esc(name)}</option>`;
export const date = (t) =>
  t ? new Date(t * 1000).toLocaleString("zh-CN", { hour12: false }) : "—";
export const field = (label, html) =>
  `<label class="field"><span>${esc(label)}</span>${html}</label>`;
export const table = (cols, body, empty = "暂无数据") =>
  `<div class="tablewrap"><table><thead><tr>${cols.map((c) => "<th>" + c + "</th>").join("")}</tr></thead><tbody>${body || `<tr><td class="empty" colspan="${cols.length}">${esc(empty)}</td></tr>`}</tbody></table></div>`;
export const cells = (a) =>
  "<tr>" + a.map((x) => "<td>" + esc(x) + "</td>").join("") + "</tr>";
export const kv = (obj) =>
  `<dl>${Object.entries(obj)
    .map(([k, v]) => `<dt>${esc(k)}</dt><dd>${esc(v || "—")}</dd>`)
    .join("")}</dl>`;
export function busy(button, fn) {
  return async () => {
    button.disabled = true;
    try {
      await fn();
    } catch (e) {
      if (e.name != "AbortError") toast(e.message);
    } finally {
      button.disabled = false;
    }
  };
}
window.addEventListener("unhandledrejection", (e) => {
  if (e.reason?.name != "AbortError")
    toast(e.reason?.message || String(e.reason));
});
window.addEventListener("error", (e) => {
  if (e.message) toast(e.message);
});
