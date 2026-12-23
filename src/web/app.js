import {
  $,
  api,
  esc,
  toast,
  opt,
  field,
  table,
  cells,
  kv,
  xlsx,
  date,
  busy,
} from "./lib.js";
import { icon as I } from "./icons.js";
import { mount } from "./diag.js";
import { renderTool } from "./tools.js";
import { operations, planning } from "./operations.js";
import { dashboard, latest } from "./dashboard.js";
import { topology, flushTopology } from "./topology.js";
import { remote } from "./remote.js";
const pages = {
  remote: [
    "远程连接",
    "square-terminal",
    "SSH、串口 Console、Telnet 与远程桌面 · 支持多会话",
  ],
  topology: ["网络拓扑", "network", "绘制设备、链路与区域，图纸自动保存在本机"],
  latest: [
    "最新测试结果",
    "activity",
    "按任务和目标查看最近一次 Ping 或端口检查",
  ],
  services: ["本地服务", "server", "文件传输、日志收集与隔离环境测试"],
  linux: ["Linux 命令", "terminal", "按用途、命令或示例检索"],
  addresses: ["IP 信息查询", "globe", "所有网卡与 IPv4 / IPv6 分类"],
  inspect: ["端口扫描", "radar", "直连设备的 TCP 业务端口"],
  hosts: ["IP 扫描与冲突检测", "network", "主机存活与 ARP 映射变化"],
  wifi: ["Wi-Fi 分析", "radio", "无线网络、信号与信道分布"],
  firewall: ["本机防火墙", "shield-check", "添加与撤销常用端口规则"],
  link: ["链路监控", "activity", "时延、抖动与中断恢复"],
  home: ["工作台", "layout-dashboard", "本地设备与监测概况"],
  devices: ["设备台账", "database", "一个清单管理所有设备及服务"],
  ping: ["Ping 测试", "activity", "ICMP 连通性与延迟统计"],
  port: ["端口测试", "cable", "TCP 与 UDP 服务检查"],
  history: ["历史记录", "history", "查询本机保存的测试结果和异常记录"],
  tools: ["诊断工具", "boxes", "网络巡检、系统服务与路径分析"],
  subnet: ["子网计算", "split", "路由汇总、反掩码与 VLAN 规划"],
  speed: ["网速测试", "gauge", "智能选点、自定义节点与实时双向测速"],
  capture: ["抓包分析", "scan-search", "实时抓包、离线 PCAP 与故障问诊"],
  settings: ["设置", "settings", "登录启动、历史记录与本地存储"],
  trace: ["路由追踪", "route", "查看到目标的逐跳路径"],
  mtr: ["持续路由追踪", "workflow", "多轮路径统计与丢包迹象"],
  dns: ["DNS 查询", "globe", "查询域名记录和解析耗时"],
  compare: ["多 DNS 对比", "list-tree", "对比不同服务器返回的记录"],
  public: ["公网 IP", "earth", "出口地址、地区与运营商"],
  nic: ["本机网卡", "monitor", "IP、MAC 与连接状态"],
  arp: ["ARP 表", "rows-3", "本机缓存的地址映射"],
  connections: ["网络连接", "plug-zap", "本机端点和关联进程"],
  http: ["网站测试", "link", "HTTP 状态码与响应耗时"],
  cert: ["证书检查", "shield-check", "HTTPS 证书与到期提醒"],
  network: ["网络配置", "server-cog", "IPv4、DHCP 与 DNS 配置"],
  traffic: ["流量监控", "chart-line", "实时速率、流量统计与导出"],
  commands: ["常用命令", "square-terminal", "Windows 网络诊断"],
};
const jobKeys = ["pingOne", "ping", "portOne", "port"];
const jobLabel = {
  pingOne: "单个 Ping",
  ping: "批量 Ping",
  portOne: "单个端口",
  port: "批量端口",
};
const chosenJob = { ping: "pingOne", port: "portOne" };
const batchRunning = () => jobs.ping?.Running || jobs.port?.Running;
const main = [
  "home",
  "devices",
  "ping",
  "port",
  "history",
  "remote",
  "tools",
  "subnet",
  "speed",
  "capture",
  "services",
  "topology",
  "settings",
];
const nav = (id) =>
  `<button data-go="${id}">${I(pages[id][1], 18)}${pages[id][0]}</button>`;
const B = (id, label, icon, cls = "") =>
  `<button id="${id}" class="${cls}">${icon ? I(icon) : ""}${label}</button>`;
let el = $("#content"),
  modal = $("#modal");
let current = "",
  clean,
  devices = [],
  info,
  groups = [],
  selected = new Set(),
  jobs = {},
  statusTimer,
  board,
  drawLatest,
  preview;
const count = (n) => n.toLocaleString("en-US");
const colors = ["ok", "blue", "warn", "ok", "blue", "ok"];
function tiles(ids) {
  return `<div class="cards">${ids.map((id, i) => `<button class="card tile" data-go="${id}"><span class="symbol ${colors[i % 6]}">${I(pages[id][1], 21)}</span><span><b>${pages[id][0]}</b><small>${pages[id][2]}</small></span>${I("chevron-right", 16)}</button>`).join("")}</div>`;
}
function metrics(items) {
  return `<div class="metrics">${items.map(([title, value, icon, style]) => `<div class="card metric"><div class="symbol ${style}">${I(icon, 21)}</div><div><small>${title}</small><strong class="num">${value}</strong></div></div>`).join("")}</div>`;
}
function setDevices(ds) {
  devices = ds;
  groups = [...new Set(ds.map((d) => d.Group))];
  selected.clear();
}
function tip(msg) {
  if (modal.open) {
    let box = $("#message");
    if (box) {
      box.textContent = msg;
      box.hidden = false;
      return;
    }
  }
  toast(msg);
}
async function start() {
  info = await api("/info");
  setDevices(await api("/inventory"));
  $("#rail").innerHTML =
    `<div class="brand"><img alt="" src="/logo.svg"><b>NetDesk</b></div>${nav("home")}<div class="navlabel">设备监测</div>${main.slice(1, 5).map(nav).join("")}<div class="navlabel">网络工具</div>${main.slice(5, -1).map(nav).join("")}<div class="railfoot">${nav("settings")}<div class="version"><span>NetDesk 1.10.3</span><span>${info.OS == "darwin" ? "macOS" : "Windows"} · 本地版</span></div></div>`;
  document.addEventListener("click", (e) => {
    const b = e.target.closest("[data-go]");
    if (b) {
      if (b.dataset.job) chosenJob[b.dataset.go] = b.dataset.job;
      go(b.dataset.go, b.dataset);
    }
  });
  await Promise.all(jobKeys.map((s) => state(s)));
  for (const k of ["ping", "port"])
    if (jobs[k].Running && !jobs[k + "One"].Running) chosenJob[k] = k;
  go("home");
}
async function state(kind, extra = {}) {
  const prev = jobs[kind];
  const q = await api("/monitor", {
    Kind: kind,
    Op: "state",
    Since: prev?.Version || 0,
    ...extra,
  });
  if (prev && jobs[kind] !== prev && (!extra.Op || extra.Op == "state")) return;
  const map = extra.Op == "start" || !prev ? new Map() : prev.map;
  for (const s of q.Rows) map.set(s.Key, s);
  jobs[kind] = { ...q, map };
  if (q.Err && prev?.Err !== q.Err) toast(q.Err);
}
function heartbeat() {
  clearInterval(statusTimer);
  let updating = false;
  statusTimer = setInterval(async () => {
    if (updating) return;
    updating = true;
    try {
      const ids = jobKeys.filter((k) => jobs[k]?.Running);
      if (!ids.length) return;
      await Promise.all(ids.map((k) => state(k)));
      if (current == "home") board?.draw();
      else if (current === "latest") drawLatest?.();
      else if (chosenJob[current]) {
        if (!jobs[chosenJob[current]].Running) el.hint();
        drawResults();
      }
    } finally {
      updating = false;
    }
  }, 1200);
}
function go(id, options = {}) {
  if (current === "home" && id === "home") {
    window.scrollTo(0, 0);
    return;
  }
  board?.close();
  board = null;
  drawLatest = null;
  // Only the workbench can preview a page-local operation. Restore that exact
  // page (including its timers and inputs) when the task is opened again.
  let restore = false;
  if (preview) {
    el.remove();
    el = preview.el;
    el.hidden = false;
    el.id = "content";
    clean = preview.clean;
    restore = id === preview.id;
    preview = null;
  } else if (id === "home" && el.activity?.()) {
    preview = { id: current, el, clean, read: el.activity };
    el.id = "parked";
    el.hidden = true;
    el = document.createElement("article");
    el.id = "content";
    preview.el.after(el);
    clean = null;
  }
  if (!restore) {
    if (clean) clean();
    clean = null;
    el.activity = null;
  }
  current = id;
  window.scrollTo(0, 0);
  const tool = !main.includes(id),
    back = id === "latest" ? "home" : "tools";
  document
    .querySelectorAll("aside button")
    .forEach((b) =>
      b.classList.toggle("active", b.dataset.go === (tool ? back : id)),
    );
  $("#top").innerHTML =
    `<div class="row">${tool ? '<button data-go="' + back + '" aria-label="返回">' + I("arrow-left") + "</button>" : ""}<div><h1>${pages[id][0]}</h1><div class="muted">${pages[id][2]}</div></div></div><div id="actions" class="row"></div>`;
  if (restore) {
    if (options.focus === "receiver") $("#lanOpen")?.click();
    if (id === "traffic") window.dispatchEvent(new Event("resize"));
    heartbeat();
    return;
  }
  el.innerHTML = "";
  el.className = "stack";
  if (id == "home") home();
  else if (id == "devices") inventory(options.view);
  else if (id === "latest") {
    $("#actions").innerHTML =
      '<button data-go="history">' + I("history") + " 历史记录</button>";
    drawLatest = latest(el, {
      jobs,
      jobLabel,
      view: options.view,
      pager,
      paged,
    });
  } else if (id == "tools")
    el.innerHTML = [
      [
        "网络巡检",
        ["addresses", "inspect", "hosts", "wifi", "traffic", "link"],
      ],
      [
        "系统与服务",
        [
          "linux",
          "services",
          "firewall",
          "network",
          "nic",
          "connections",
          "arp",
          "commands",
        ],
      ],
      [
        "路径与解析",
        ["trace", "mtr", "dns", "compare", "public", "http", "cert"],
      ],
    ]
      .map(
        ([label, ids]) =>
          "<h3>" +
          label +
          "</h3>" +
          tiles(ids.filter((k) => k != "commands" || info.OS == "windows")),
      )
      .join("");
  else if (id === "remote")
    clean = remote(el, info, options.focus, options.importRows);
  else if (id === "topology") clean = topology(el);
  else if (id == "subnet")
    planning(el, () => renderTool(id, $("#planBody"), info));
  else if (operations[id]) clean = operations[id](el, info, options.focus);
  else if (id == "ping" || id == "port") monitor(id, options.target);
  else if (id == "history") history(options.focus);
  else if (id == "settings") settings();
  else if (
    ["capture", "traffic", "nic", "arp", "connections", "commands"].includes(id)
  )
    clean = mount(id, el);
  else clean = renderTool(id, el, info);
  if (id === "speed" && options.focus === "receiver") $("#lanOpen").onclick();
  heartbeat();
}
function home() {
  $("#actions").innerHTML =
    `<span class="badge ok"><i class="dot"></i> 本地运行中</span>`;
  el.innerHTML = `<div id="summary"></div>
 <section id="taskBoard" class="card">
 <div class="titlebar"><div class="row"><h3>正在进行的任务</h3><span class="badge ok" id="activeCount"></span></div><small>自动刷新 · 点击查看详情</small></div>
 <p id="taskNotice" class="note" hidden></p>
 <div id="live"></div>
 <div class="row" id="idle">暂无运行中的任务 <button class="text" data-go="ping">Ping 测试</button><button class="text" data-go="port">端口测试</button><button class="text" data-go="link">链路监控</button></div>
 <div class="row" id="lastTasks" hidden></div>
 </section><section class="hero"><div><h2>${devices.length ? "设备台账已就绪" : "从一份设备清单开始"}</h2><p>${devices.length ? `已载入 ${count(devices.length)} 条记录，分布于 ${count(groups.length)} 个分组。` : "导入 TXT 或 Excel，统一管理设备、检查连通性和端口状态。"}</p><div class="row">${devices.length ? '<button class="primary" data-go="devices">' + I("database") + " 查看台账</button>" : B("load", "导入设备", "file-up", "primary")}${devices.length ? B("load", "导入清单", "file-up", "text") : B("template", "下载 Excel 模板", "download", "text")}</div></div><img src="/art.svg" alt=""></section><div class="titlebar section"><h3>常用工具</h3><button class="text" data-go="tools">更多诊断工具 ${I("arrow-right", 15)}</button></div>${tiles(["ping", "port", "subnet", "speed", "capture", "traffic"])}`;
  board = dashboard(el, { jobs, devices, jobLabel, pages, preview });
  $("#load").onclick = importer;
  if ($("#template")) $("#template").onclick = template;
}
const columns = ["设备名称", "IP / 域名", "端口", "协议", "分组"];
const row = (d) => [d.Name, d.IP, String(d.Port || ""), d.Proto, d.Group];
const template = () =>
  xlsx(
    [
      columns,
      ["办公网关", "192.168.1.1", "", "", "总部"],
      ["业务服务器", "www.example.com", "443", "TCP", "总部"],
      ["DNS 服务器", "192.168.1.20", "53", "UDP", "分部"],
    ],
    "设备导入模板",
  );
function importer() {
  let preview,
    seq = 0;
  modal.innerHTML = `<div class="editor"><div class="titlebar"><h2>导入设备清单</h2>${B("close", "", "x", "text")}</div><label class="drop">${I("file-up", 28)}<b id="fileName">选择 TXT 或 Excel 文件</b><small>.txt / .xlsx · 读取第一张工作表 · TXT 16 MB · Excel 64 MB</small><input id="file" type="file" hidden accept=".txt,.xlsx"></label><div class="titlebar"><b>或直接粘贴</b>${B("importTemplate", "Excel 模板", "download", "text")}</div><textarea rows="4" id="paste" placeholder="192.168.1.1&#10;网站 www.example.com 443 TCP 总部&#10;DNS服务器 192.168.1.20 53 UDP 分部"></textarea><small>每行一个 IP 或域名，或按设备名称、IP / 域名、端口、协议、分组排列。留空中间字段请用制表符。</small><div class="row"><select id="merge">${opt("append", "追加并去重") + opt("replace", "替换现有台账")}</select><span class="grow"></span>${B("preview", "预览数据", "scan-eye") + B("apply", "确认导入", "check", "primary")}</div><div id="message" class="banner warn" hidden></div><div id="previewBox"></div></div>`;
  modal.showModal();
  $("#apply").disabled = true;
  modal.onclose = () => {
    seq++;
  };
  $("#close").onclick = () => modal.close();
  $("#importTemplate").onclick = async () => {
    try {
      tip("模板已保存至 " + (await template()));
    } catch (e) {
      tip(e.message);
    }
  };
  function reset() {
    seq++;
    preview = null;
    $("#previewBox").innerHTML = "";
    $("#message").hidden = true;
    $("#apply").disabled = true;
  }
  $("#file").onchange = () => {
    reset();
    $("#paste").value = "";
    $("#fileName").textContent = $("#file").files[0]?.name || "选择文件";
    $("#preview").click();
  };
  $("#paste").oninput = () => {
    reset();
    $("#file").value = "";
    $("#fileName").textContent = "选择 TXT 或 Excel 文件";
  };
  $("#preview").onclick = busy($("#preview"), async () => {
    reset();
    const n = seq,
      file = $("#file").files[0],
      data = file || new Blob([$("#paste").value]);
    if (!data.size) return tip("请选择文件或粘贴清单");
    try {
      $("#previewBox").textContent = "正在读取清单…";
      let p = await api(
        "/inventory?op=parse&xlsx=" +
          (file?.name.toLowerCase().endsWith(".xlsx") ? 1 : 0),
        data,
      );
      if (n != seq || !modal.open) return;
      preview = p;
      $("#apply").disabled = !p.Rows.length;
      $("#previewBox").innerHTML =
        `<div class="stack"><b>有效 ${count(p.Rows.length)}　重复 ${p.Duplicates}　错误 ${p.Errors}</b>${p.Errors ? "<details><summary>查看错误行（前 50 条）</summary>" + p.Bad.map(esc).join("<br>") + "</details>" : ""}${table(
          columns,
          p.Rows.slice(0, 4)
            .map((d) => cells(row(d)))
            .join(""),
        )}</div>`;
      modal.scrollTop = modal.scrollHeight;
    } catch (e) {
      $("#previewBox").textContent = "";
      tip(e.message);
    }
  });
  $("#apply").onclick = busy($("#apply"), async () => {
    try {
      if (!preview) return;
      if (batchRunning()) return tip("请先停止监测，再更新台账");
      const append = $("#merge").value == "append";
      if (
        !append &&
        devices.length &&
        !confirm("替换台账会移除当前设备记录，已有历史仍保留。继续吗？")
      )
        return;
      let ds = append ? devices.slice() : [],
        seen = new Set(ds.map((x) => JSON.stringify(row(x))));
      for (const d of preview.Rows) {
        const k = JSON.stringify(row(d));
        if (!seen.has(k)) {
          seen.add(k);
          ds.push(d);
        }
      }
      await api("/inventory?op=save", ds);
      setDevices(ds);
      modal.close();
      go("devices");
      toast("台账已保存，共 " + count(ds.length) + " 条");
    } catch (e) {
      tip(e.message);
    }
  });
}
function pager(total, p, size) {
  return `<div class="row pager between"><span>共 ${count(total)} 条</span><div class="row">${B("prev", "", "chevron-left")}<span>${p + 1} / ${Math.max(1, Math.ceil(total / size))}</span>${B("next", "", "chevron-right")}</div></div>`;
}
function paged(total, p, size, cb) {
  $("#prev").disabled = p == 0;
  $("#next").disabled = (p + 1) * size >= total;
  $("#prev").onclick = () => cb(p - 1);
  $("#next").onclick = () => cb(p + 1);
}
function inventory(view = "all") {
  $("#actions").innerHTML =
    B("template", "模板", "download") +
    B("load", "导入设备", "file-up", "primary");
  $("#template").onclick = template;
  $("#load").onclick = importer;
  el.innerHTML = `<div class="row"><div class="jobtabs" id="deviceViews"><button data-view="all">全部记录</button><button data-view="targets">监测目标</button><button data-view="services">服务记录</button></div><span id="viewHint" class="note"></span></div><div class="card pad0"><div class="row inset"><input type="search" id="query" placeholder="搜索名称、IP、域名或端口" class="grow"><select id="group">${opt("", "所有分组") + groups.map((g) => opt(g)).join("")}</select>${B("all", "选择筛选结果") + B("reset", "取消选择") + B("export", "导出", "download")}</div><div id="devices"></div></div><div class="row card" id="deviceSelection"><strong id="chosen"></strong><span class="grow"></span>${B("delete", "移除", "trash-2", "danger") + B("toTerminals", "导入终端", "square-terminal") + B("toPing", "Ping 测试", "activity") + B("toPort", "端口测试", "cable", "primary")}</div>`;
  let filtered = [],
    p = 0,
    grouped = new Map(),
    exact = "";
  function choose(value) {
    view = value;
    exact = "";
    $("#query").value = "";
    $("#group").value = "";
    const unique = view === "targets";
    for (const b of document.querySelectorAll("#deviceViews button"))
      b.setAttribute("aria-pressed", b.dataset.view === view);
    for (const id of ["deviceSelection", "all", "reset"])
      $("#" + id).hidden = unique;
    $("#viewHint").textContent = unique
      ? "每个 IP 或域名显示一次，点击地址查看全部关联记录"
      : view === "services"
        ? "只显示已填写端口的台账记录"
        : "显示台账中的所有设备与服务";
    filter();
  }
  const targetCols = ["IP / 域名", "设备名称", "台账条数", "服务记录", "分组"];
  function targetFields(ip) {
    const v = grouped.get(ip);
    return [
      ip,
      [...v.names].join("、") || "—",
      v.n,
      v.services,
      [...v.groups].join("、") || "—",
    ];
  }
  function draw(n = 0) {
    p = n;
    const list = filtered.slice(n * 100, n * 100 + 100);
    if (view === "targets") {
      $("#devices").innerHTML =
        table(
          targetCols,
          list
            .map(
              (ip) =>
                '<tr><td><button class="text" data-ip="' +
                esc(ip) +
                '">' +
                esc(ip) +
                " " +
                I("arrow-right", 14) +
                "</button></td>" +
                targetFields(ip)
                  .slice(1)
                  .map((v) => "<td>" + esc(v) + "</td>")
                  .join("") +
                "</tr>",
            )
            .join(""),
          "暂无符合条件的监测目标",
        ) + pager(filtered.length, n, 100);
      paged(filtered.length, n, 100, draw);
      return;
    }
    $("#devices").innerHTML =
      table(
        ['<input type="checkbox" id="page" title="选择本页">', ...columns],
        list
          .map(
            (i) =>
              `<tr><td><input type="checkbox" data-i="${i}" ${selected.has(i) ? "checked" : ""}></td>${row(
                devices[i],
              )
                .map((x) => "<td>" + esc(x || "—") + "</td>")
                .join("")}</tr>`,
          )
          .join(""),
        "暂无匹配的设备，可点击右上角导入",
      ) + pager(filtered.length, n, 100);
    paged(filtered.length, p, 100, draw);
    $("#page").checked = list.length > 0 && list.every((i) => selected.has(i));
    $("#page").onchange = (e) => {
      list.forEach((i) =>
        e.target.checked ? selected.add(i) : selected.delete(i),
      );
      draw(n);
    };
    $("#chosen").textContent = selectionText();
    $("#devices .tablewrap").onchange = (e) => {
      if (e.target.id == "page") return;
      const i = +e.target.dataset.i;
      e.target.checked ? selected.add(i) : selected.delete(i);
      $("#chosen").textContent = selectionText();
      $("#page").checked = list.every((i) => selected.has(i));
    };
  }
  function filter() {
    let s = $("#query").value.trim().toLowerCase(),
      g = $("#group").value;
    filtered = [];
    grouped.clear();
    devices.forEach((d, i) => {
      if (
        (view !== "services" || d.Port) &&
        (!g || d.Group == g) &&
        (exact
          ? d.IP === exact
          : !s || row(d).join(" ").toLowerCase().includes(s))
      ) {
        if (view !== "targets") {
          filtered.push(i);
          return;
        }
        if (!grouped.has(d.IP)) {
          grouped.set(d.IP, {
            names: new Set(),
            groups: new Set(),
            services: 0,
            n: 0,
          });
          filtered.push(d.IP);
        }
        const v = grouped.get(d.IP);
        if (d.Name) v.names.add(d.Name);
        if (d.Group) v.groups.add(d.Group);
        v.n++;
        if (d.Port) v.services++;
      }
    });
    draw();
  }
  $("#query").oninput = () => {
    exact = "";
    filter();
  };
  $("#group").onchange = filter;
  $("#devices").onclick = (e) => {
    const b = e.target.closest("[data-ip]");
    if (!b) return;
    choose("all");
    exact = b.dataset.ip;
    $("#query").value = exact;
    filter();
  };
  $("#deviceViews").onclick = (e) => {
    const v = e.target.dataset.view;
    if (v) choose(v);
  };
  choose(view);
  function actionable() {
    return [...selected].filter((i) => view !== "services" || devices[i].Port);
  }
  function selectionText() {
    const visible = actionable().length;
    return (
      "已选 " +
      count(visible) +
      " 条（跨页）" +
      (visible < selected.size ? " · 已排除无端口记录" : "")
    );
  }
  $("#all").onclick = () => {
    filtered.forEach((i) => selected.add(i));
    draw(p);
  };
  $("#reset").onclick = () => {
    selected.clear();
    draw(p);
  };
  $("#export").onclick = () =>
    view === "targets"
      ? xlsx([targetCols, ...filtered.map(targetFields)], "监测目标")
      : xlsx(
          [
            columns,
            ...(actionable().length ? actionable() : filtered).map((i) =>
              row(devices[i]),
            ),
          ],
          "设备台账",
        );
  $("#delete").onclick = async () => {
    const remove = new Set(actionable());
    if (!remove.size) return toast("请先勾选记录");
    if (batchRunning()) return toast("请先停止监测");
    if (confirm("从台账移除已选的 " + remove.size + " 条记录？")) {
      const ds = devices.filter((_, i) => !remove.has(i));
      await api("/inventory?op=save", ds);
      setDevices(ds);
      inventory();
    }
  };
  $("#toTerminals").onclick = () => {
    const rows = actionable().map((i) => devices[i]);
    if (!rows.length) return toast("请先勾选要导入的设备");
    go("remote", { importRows: rows });
  };
  for (let [id, k] of [
    ["toPing", "ping"],
    ["toPort", "port"],
  ])
    $("#" + id).onclick = () => {
      if (!actionable().length) return toast("请先选择目标");
      selected = new Set(actionable());
      chosenJob[k] = k;
      go(k);
    };
}

function monitor(base, focusTarget) {
  const k = chosenJob[base],
    single = k !== base,
    port = base === "port",
    j = jobs[k];
  $("#actions").innerHTML =
    '<button data-go="devices">' +
    I("database") +
    " 设备台账</button>" +
    (single ? "" : B("load", "导入设备", "file-up", "primary"));
  if (!single) $("#load").onclick = importer;
  const saved = info.Options[k] || {};
  const tabs = [base + "One", base]
    .map(
      (id) =>
        `<button data-go="${base}" data-job="${id}" aria-pressed="${id === k}">${jobLabel[id]}<i class="dot" hidden></i></button>`,
    )
    .join("");
  const target = single
    ? field(
        "目标 IP 或域名",
        `<input id="oneIP" autocomplete="off" spellcheck="false" placeholder="IP 或 www.example.com" value="${esc(saved.ip || "")}">`,
      ) +
      (port
        ? field(
            "端口",
            `<input id="onePort" type="number" placeholder="1–65535" min="1" max="65535" value="${saved.port || ""}">`,
          )
        : "")
    : ` ${field("监测范围", `<select id="scope" style="max-width:230px">${selected.size ? opt("selected", "已勾选 · " + selected.size) : ""}${opt("all", "全部记录 · " + devices.length)}${groups.map((g, i) => opt(i, "分组 · " + g)).join("")}</select>`)}
`;
  el.innerHTML = `<div class="row"><div class="jobtabs" role="group" aria-label="测试范围">${tabs}</div><span class="note">${single ? "支持 IPv4 和域名，无需导入台账" : "从台账选择全部、分组或已勾选的设备"}</span></div>
  <div class="card stack"><div class="row" id="controls" style="align-items:end">
  ${target}
  ${port ? field(single ? "协议" : "默认协议", '<select id="protocol"><option>TCP</option><option>UDP</option></select>') : ""}
 ${field("运行模式", `<select id="mode">${opt("once", "单次测试") + opt("loop", "持续监测")}</select>`)}
 ${field("超时 (ms)", `<input id="timeout" type="number" min="200" max="10000" value="${saved.timeout || 1500}">`)}
 ${field("轮间隔 (秒)", `<input id="interval" type="number" min="2" max="86400" value="${saved.interval || 30}">`)}
 <span class="grow"></span><span id="buttons" class="row"></span></div>
 <div class="note" id="scopehint"></div>
 <div class="titlebar"><span id="jobsummary"></span><span id="pending" class="muted small"></span></div><progress id="progress" value="0" max="1"></progress></div>
 <div id="stats"></div><div class="card pad0"><div class="row inset"><h3>${single ? "逐次结果" : "测试结果"}</h3>${single ? "<small>最近 100 次，完整记录见历史</small>" : ""}<span class="grow"></span><input ${single ? "hidden" : ""} id="resquery" placeholder="搜索名称、IP、域名或端口"><label class="small"><input id="badOnly" type="checkbox"> 仅看异常</label>${B("export", "导出 Excel", "download")}</div><div id="results"></div></div>
 <div class="note">${port ? (single ? "" : "清单中的协议优先。") + "UDP 默认发送一个零字节值，53 端口使用 localhost 查询。未响应不能证明端口关闭。" : "Ping 无响应可能是设备限制 ICMP，建议结合端口测试判断。"} 每轮通过系统 DNS 重新解析域名，测试首个可用 IPv4。解析和测试分别计时。仅用于获授权的设备。</div>`;
  const mode = $("#mode"),
    scope = $("#scope");
  if (
    !single &&
    j.Running &&
    saved.scope !== undefined &&
    [...scope.options].some((o) => o.value === saved.scope)
  )
    scope.value = saved.scope;
  mode.value = saved.loop ? "loop" : "once";
  if (port) $("#protocol").value = saved.proto || "TCP";
  const indexes = () =>
    scope.value == "selected"
      ? [...selected]
      : devices.flatMap((d, i) =>
          scope.value == "all" || d.Group == groups[+scope.value] ? [i] : [],
        );
  function hint() {
    $("#interval").disabled = mode.value != "loop" || jobs[k].Running;
    if (single) {
      $("#scopehint").hidden = true;
      return;
    }
    let a = indexes().map((i) => devices[i]);
    let m = new Set(
      a
        .filter((x) => !port || x.Port)
        .map((d) =>
          port
            ? d.IP + " " + d.Port + " " + (d.Proto || $("#protocol").value)
            : d.IP,
        ),
    );
    $("#scopehint").textContent = jobs[k].Running
      ? "当前任务已锁定 " +
        jobs[k].Total +
        " 个目标。更改台账选择不会影响本轮监测。"
      : a.length
        ? `选中 ${count(a.length)} 条记录 · 去重后 ${count(m.size)} 个目标${port ? " · 无端口记录自动跳过" : ""}`
        : "请先导入台账，或在设备台账中选择记录。";
  }
  $("#controls").onchange = hint;
  if (single) {
    $("#controls").onkeydown = (e) => {
      if (e.key === "Enter" && e.target.tagName === "INPUT" && !e.isComposing)
        $("#start")?.click();
    };
    $("#controls").oninput = () => {
      if (jobs[k].Running) return;
      saved.ip = $("#oneIP").value;
      saved.port = Number($("#onePort")?.value || 0);
      saved.proto = $("#protocol")?.value;
      saved.loop = mode.value === "loop";
      saved.timeout = Number($("#timeout").value);
      saved.interval = Number($("#interval").value);
    };
  }
  hint();
  el.hint = hint;

  el.page = 0;
  el.focusKey = single ? "" : focusTarget || "";
  $("#resquery").value = el.focusKey;
  $("#resquery").type = "search";
  $("#resquery").oninput = $("#badOnly").onchange = (e) => {
    if (e.target.id === "resquery") el.focusKey = "";
    el.page = 0;
    drawResults();
  };
  el.act = async (op) => {
    const data = { Op: op };
    if (op == "start") {
      if (!single && !devices.length) return importer();
      const ids = single ? [] : indexes(),
        ip = $("#oneIP")?.value.trim() || "",
        number = Number($("#onePort")?.value || 0),
        loop = mode.value == "loop",
        interval = loop ? Number($("#interval").value) : 30,
        timeout = Number($("#timeout").value),
        proto = $("#protocol")?.value || "TCP";
      if (single && !ip) return toast("请输入目标 IP 或域名 地址");
      if (
        single &&
        port &&
        (!Number.isInteger(number) || number < 1 || number > 65535)
      )
        return toast("端口应为 1–65535 的整数");
      if (!Number.isInteger(timeout) || timeout < 200 || timeout > 10000)
        return toast("超时应为 200–10000 毫秒的整数");
      if (!Number.isInteger(interval) || interval < 2 || interval > 86400)
        return toast("轮间隔应为 2–86400 秒的整数");
      if (
        !single &&
        !confirm(
          `将对所选范围的 ${ids.length} 条记录进行${loop ? "持续" : "单次"}${port ? "端口测试" : " Ping"}。请确认这些设备均已获得测试授权。`,
        )
      )
        return;
      Object.assign(saved, {
        interval: loop ? interval : info.Options[k]?.interval || 30,
        timeout,
        proto,
        loop,
        scope: scope?.value,
        ip,
        port: number,
      });
      Object.assign(data, {
        Loop: loop,
        Default: proto,
        IDs: ids,
        IP: ip,
        Port: number,
        Interval: interval,
        Timeout: timeout,
      });
      el.page = 0;
    }
    await state(k, data);
    if (single && op === "start") {
      $("#toast").hidden = true;
      const started = jobs[k];
      setTimeout(async () => {
        if (jobs[k] !== started || !started.Running) return;
        await state(k);
        if (chosenJob[current] === k) drawResults();
        else if (current === "home") board?.draw();
      }, 350);
    }
    if (current === "home") board?.draw();
    if (current === "latest") drawLatest?.();
    if (chosenJob[current] === k) {
      if (op === "start") {
        $("#badOnly").checked = false;
        $("#resquery").value = "";
        el.focusKey = "";
      }
      el.hint();
      drawResults();
    }
  };
  drawResults();
}
function drawResults() {
  const k = chosenJob[current],
    single = k !== current,
    j = jobs[k];
  if (!j || !$("#results")) return;
  for (const button of document.querySelectorAll(".jobtabs button")) {
    button.querySelector("i").hidden = !jobs[button.dataset.job].Running;
  }
  const a = [...j.map.values()],
    ok = a.filter((x) => x.N && !x.Fail).length,
    bad = a.filter((x) => x.Fail).length;
  $("#buttons").innerHTML = j.Running
    ? B("pause", j.Paused ? "继续" : "暂停", j.Paused ? "play" : "pause") +
      B("stop", "停止", "square", "danger")
    : B(
        "start",
        single || devices.length ? "开始测试" : "导入清单",
        single || devices.length ? "play" : "file-up",
        "primary",
      );
  $("#controls")
    .querySelectorAll("select,input")
    .forEach(
      (x) =>
        (x.disabled =
          j.Running || (x.id == "interval" && $("#mode").value != "loop")),
    );
  for (const op of ["pause", "start", "stop"]) {
    const b = $("#" + op);
    if (b) b.onclick = busy(b, () => el.act(op));
  }
  $("#progress").max = j.Total || 1;
  $("#progress").value = j.Done;
  $("#jobsummary").textContent =
    j.Err ||
    (!j.Total
      ? "尚未开始"
      : (j.Paused ? "已暂停" : j.Running ? "监测中" : "已结束") +
        " · 第 " +
        j.Round +
        " 轮");
  $("#pending").textContent = `本轮进度　${j.Done} / ${j.Total}`;
  if (single) return drawSingle(j);
  $("#stats").innerHTML = metrics([
    ["目标数", count(j.Total), "server", "blue"],
    ["成功", count(ok), "circle-check", "ok"],
    ["异常 / 未响应", count(bad), "circle-alert", "warn"],
    ["尚无结果", count(a.length - ok - bad), "clock-3", "blue"],
  ]);
  const cols = [
    "设备名称",
    "目标 / 协议",
    "最新状态",
    "实际 IPv4",
    "最新 ms",
    "平均 ms",
    "成功 / 总计",
    k == "ping" ? "丢包率" : "未成功率",
    "连续失败",
    "最近检查",
  ];
  const q = $("#resquery").value.toLowerCase(),
    badOnly = $("#badOnly").checked;
  const name = (x) => x.Name || "—";
  const filtered = a.filter(
    (x) =>
      (!badOnly || x.Fail) &&
      (el.focusKey
        ? x.Key === el.focusKey
        : !q ||
          (x.Key + name(x) + (x.Resolved || "")).toLowerCase().includes(q)),
  );
  const fields = (x) => [
    name(x),
    x.Key,
    x.Status,
    x.Resolved || "—",
    x.MS ? x.MS.toFixed(2) : "—",
    x.OK ? x.Avg.toFixed(2) : "—",
    x.OK + " / " + x.N,
    failureRate(x),
    String(x.Fail),
    date(x.T),
  ];
  const p = (el.page = Math.min(
    el.page,
    Math.max(0, Math.ceil(filtered.length / 100) - 1),
  ));
  const old = $("#results .tablewrap"),
    scroll = [old?.scrollLeft || 0, old?.scrollTop || 0];
  $("#results").innerHTML =
    table(
      cols,
      filtered
        .slice(p * 100, p * 100 + 100)
        .map(
          (x) =>
            "<tr>" +
            fields(x)
              .map((f, i) =>
                i == 2
                  ? `<td><span class="badge ${!x.N ? "" : x.Fail ? (x.Status == "无响应" ? "warn" : "err") : "ok"}">${esc(f)}</span></td>`
                  : "<td>" + esc(f) + "</td>",
              )
              .join("") +
            "</tr>",
        )
        .join(""),
      "暂无匹配结果",
    ) + pager(filtered.length, p, 100);
  $("#results .tablewrap").scrollTo(...scroll);
  paged(filtered.length, p, 100, (n) => {
    el.page = n;
    drawResults();
  });
  $("#export").disabled = !filtered.length;
  $("#export").onclick = () =>
    xlsx([cols, ...filtered.map(fields)], pages[k][0] + "结果");
}
function failureRate(r) {
  const n = r.N - (current === "ping" ? r.DNSFailures || 0 : 0);
  return n ? (((n - r.OK) / n) * 100).toFixed(1) + "%" : "—";
}
function drawSingle(j) {
  const result = j.map.values().next().value;
  const r = result || { N: 0, OK: 0 };
  const percent = failureRate(r);
  $("#pending").textContent = r.Key || "";
  $("#stats").innerHTML = metrics([
    [
      "最新状态",
      esc(!j.Running && !r.N ? "—" : r.Status || "—"),
      "activity",
      !r.N ? "blue" : r.Fail ? "warn" : "ok",
    ],
    ["成功 / 总计", r.OK + " / " + r.N, "circle-check", "ok"],
    [
      current === "ping" ? "丢包率" : "未成功率",
      percent,
      "circle-alert",
      r.OK < r.N ? "warn" : "ok",
    ],
    ["平均耗时 (ms)", r.OK ? r.Avg.toFixed(2) : "—", "timer", "blue"],
  ]);
  const cols = [
    "次数",
    "检查时间",
    "目标 / 协议",
    "状态",
    "实际 IPv4",
    "耗时 (ms)",
    "连续失败",
  ];
  const rows = (j.Recent || [])
    .slice()
    .reverse()
    .filter((x) => !$("#badOnly").checked || x.Fail);
  const fields = (x) => [
    String(x.N),
    date(x.T),
    x.Key,
    x.Status,
    x.Resolved || "—",
    x.Fail ? "—" : x.MS.toFixed(2),
    String(x.Fail),
  ];
  const scrollTop = $("#results .tablewrap")?.scrollTop || 0;
  $("#results").innerHTML = table(
    cols,
    rows
      .map(
        (x) =>
          "<tr>" +
          fields(x)
            .map((v, i) =>
              i === 3
                ? `<td><span class="badge ${x.Fail ? "warn" : "ok"}">${esc(v)}</span></td>`
                : "<td>" + esc(v) + "</td>",
            )
            .join("") +
          "</tr>",
      )
      .join(""),
    r.N
      ? "没有匹配结果"
      : j.Running
        ? "正在等待响应…"
        : "输入目标后点击「开始测试」或按回车",
  );
  $("#results .tablewrap").scrollTop = scrollTop;
  $("#export").disabled = !rows.length;
  $("#export").onclick = () =>
    xlsx([cols, ...rows.map(fields)], jobLabel[chosenJob[current]] + "结果");
}
function history(focus) {
  el.innerHTML = `<div class="card pad0"><div class="row inset"><select id="tab">${Object.entries(
    {
      event: "异常与恢复",
      detail: "测试明细",
      hourly: "每小时统计",
      daily: "每日可用率",
      speed: "测速记录",
      clients: "服务客户端",
    },
  )
    .map(([x, y]) => opt(x, y))
    .join(
      "",
    )}</select><input type="date" id="when"><input class="grow" id="keyword" placeholder="IP / 域名 / 端口 / 协议">${B("find", "查询", "search", "primary") + B("out", "导出本页", "download") + B("clearSpeed", "仅清理测速历史", "trash-2", "danger") + B("clearHistory", "清理历史记录", "trash-2", "danger")}</div><div id="records"></div></div><p class="note" id="histHint">统计只包含已完成的检查。状态变化按目标和协议记录。详细记录的保存期限可在设置中调整。</p>`;
  let seq = 0;
  const hint = $("#histHint").textContent;
  if (focus === "clients") $("#tab").value = "clients";
  function historyFilter() {
    const day = $("#when").value;
    const start = day ? new Date(day + "T00:00:00") : null;
    const From = start ? start.getTime() / 1000 : 0;
    const Until = start ? start.setDate(start.getDate() + 1) / 1000 : 0;
    return { Tab: $("#tab").value, From, Until, Search: $("#keyword").value };
  }
  async function find(p = 0) {
    const n = ++seq,
      params = historyFilter(),
      tab = params.Tab;
    $("#clearSpeed").hidden = tab !== "speed";
    const rows = await api("/history", { ...params, Offset: p * 100 });
    if (n != seq || current != "history") return;
    const aggregate = ["hourly", "daily"].includes(tab);
    let cols = aggregate
      ? ["统计起点", "目标", "成功", "总数", "成功率", "平均延迟 ms"]
      : ["时间", "目标", "结果", "延迟 ms"];
    let data = rows
      .slice(0, 100)
      .map((x) => [
        date(x.T),
        x.Key,
        ...(aggregate
          ? [String(x.OK), String(x.N), ((100 * x.OK) / x.N).toFixed(2) + "%"]
          : [x.Status]),
        x.MS ? x.MS.toFixed(2) : "—",
      ]);
    $("#histHint").textContent =
      tab === "clients"
        ? "按最近活动时间筛选。TCP 每条连接单独记录，UDP 同一来源在 60 秒内合并。保存期限跟随异常及恢复记录。"
        : hint;
    $("#keyword").placeholder =
      tab === "clients"
        ? "客户端 IP / 服务 / 端口 / MAC"
        : "IP / 域名 / 端口 / 协议";
    if (tab === "clients") {
      cols = [
        "最近活动",
        "服务",
        "客户端 IP 与端口",
        "本机地址",
        "首次连接 / 活动",
        "请求数",
        "最后动作",
        "TCP 断开时间",
      ];
      data = rows
        .slice(0, 100)
        .map((x) => [
          date(x.Last),
          x.Kind,
          x.Peer,
          x.Local,
          date(x.First),
          x.Count,
          x.Action,
          date(x.Ended),
        ]);
    }
    $("#records").innerHTML =
      table(cols, data.map(cells).join(""), "该时间范围内暂无记录") +
      `<div class="row pager"><span class="grow">第 ${p + 1} 页 · 本页 ${data.length} 条</span>${B("prev", "上一页") + B("next", "下一页")}</div>`;
    $("#prev").disabled = p == 0;
    $("#next").disabled = rows.length < 101;
    $("#prev").onclick = () => find(p - 1);
    $("#next").onclick = () => find(p + 1);
    $("#out").disabled = !data.length;
    $("#out").onclick = () => xlsx([cols, ...data], "历史记录");
  }
  $("#clearHistory").onclick = () => {
    const tab = $("#tab"),
      label = tab.selectedOptions[0].textContent;
    const filter = historyFilter();
    const filtered = !!(filter.Until || filter.Search);
    const dateText = $("#when").value;
    modal.onclose = null;
    modal.innerHTML = `<div class="editor"><h2>清理历史记录</h2>
     ${
       filtered
         ? `<label><input type="radio" name="clearScope" value="filtered" checked> 清理「${esc(label)}」中符合当前条件的记录（含其他页）</label>
     <small>日期 · ${esc(dateText || "全部")}　关键词 · ${esc(filter.Search || "全部")}</small>`
         : ""
     }
     <label><input type="radio" name="clearScope" value="category" ${filtered ? "" : "checked"}> 清理「${esc(label)}」全部记录，忽略日期和关键词</label>
     <label><input type="radio" name="clearScope" value="history"> 清理所有历史，包括异常与恢复、测试明细、小时与每日统计、测速记录及服务客户端记录</label>
     <div id="message" class="banner warn">删除后无法恢复。台账、设置和运行中的任务会保留。持续监测会继续写入新记录，各类历史独立保存。</div>
     <div class="row"><span class="grow"></span><button id="cancelClear" autofocus>取消</button><button id="doClear" class="danger">确认清理</button></div></div>`;
    modal.showModal();
    $("#cancelClear").onclick = () => modal.close();
    $("#doClear").onclick = busy($("#doClear"), async () => {
      const Scope = modal.querySelector("input:checked").value;
      try {
        const d = await api("/clear-history", {
          ...filter,
          Scope,
          Confirm: true,
        });
        modal.close();
        if (current === "history") await find();
        toast(`已清理 ${count(d.Deleted)} 条历史记录`);
      } catch (e) {
        tip(e.message);
      }
    });
  };

  $("#clearSpeed").onclick = busy($("#clearSpeed"), async () => {
    if (
      $("#tab").value !== "speed" ||
      !confirm(
        "清除全部公网和内网测速记录？包括未显示和已筛选的历史，无法恢复。",
      )
    )
      return;
    await api("/erase", { Scope: "speed", Confirm: true });
    if (current === "history") await find();
    toast("测速历史已清理");
  });
  $("#find").onclick = $("#tab").onchange = () => find();
  find();
}
function settings() {
  const prefs = {
    Detail: "每次测试明细",
    Hour: "每小时统计",
    Event: "异常及恢复、服务客户端记录",
    Day: "每日可用率",
    Speed: "网速记录",
  };
  el.innerHTML = `<div class="card stack"><h3>启动和关闭</h3><label><input id="auto" type="checkbox" ${info.Auto ? "checked" : ""}> 登录系统时自动打开 NetDesk</label><p class="note">关闭窗口后监测继续运行。从${info.OS == "darwin" ? "顶部菜单栏 ◈ ND" : "系统托盘（右键）"}退出可停止任务。电脑休眠或注销后无法监测。</p></div><div class="card stack"><h3>历史数据保存期限</h3>${Object.entries(
    prefs,
  )
    .map(
      ([k, v]) =>
        `<div class="row"><span class="grow">${v}</span><input id="pref${k}" type="number" min="1" max="3650" value="${info.Prefs[k]}" style="width:105px">天</div>`,
    )
    .join(
      "",
    )}<p class="note">设备清单、分组和设置长期保存。到期记录自动清理。抓包文件由你手动保存和删除。</p><div class="row">${B("update", "保存设置", "save", "primary")}</div></div><div class="card stack"><h3>本地数据</h3><p class="note">数据库目录　${esc(info.Home)}<br>导出文件　用户主目录 / Downloads / NetDesk<br>公网测速和公网 IP 查询仅在你点击后连接外部服务。</p><div><button class="danger" id="eraseAll">清除所有应用数据</button></div><small>保留已导出文件、系统配置备份、登录启动和手动添加的防火墙规则。清除时将停止本地服务和内网测速接收端。</small></div>`;
  $("#eraseAll").onclick = busy($("#eraseAll"), async () => {
    if (
      !confirm(
        "确定清除所有应用数据？将断开 SSH、串口和 Telnet，删除终端库、已存密码、分组和已信任的 SSH 主机指纹，停止监测、抓包、所有本地服务和内网测速接收端，删除台账、拓扑图和自定义图标、全部历史、测试配置、自定义节点、模型配置与密钥、内存抓包和服务日志，关闭诊断 API。将尝试撤销共享服务临时规则，保留导出文件、系统备份和其他系统设置。此操作无法恢复。",
      )
    )
      return;
    await flushTopology();
    await api("/erase", { Scope: "all", Confirm: true });
    location.reload();
  });
  $("#update").onclick = busy($("#update"), async () => {
    let p = { Auto: $("#auto").checked };
    for (const k of Object.keys(prefs)) p[k] = Number($("#pref" + k).value);
    if (
      Object.keys(prefs).some((k) => p[k] < info.Prefs[k]) &&
      !confirm("缩短期限将清除过期历史，无法恢复。确定继续？")
    )
      return;
    await api("/prefs", p);
    info.Prefs = p;
    info.Auto = p.Auto;
    toast("设置已保存");
  });
}
start().catch((e) => {
  el.textContent = "无法打开工作台 · " + e.message;
});
