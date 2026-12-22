import { $, post, api, esc, opt, field } from "./lib.js";
import { icon as I } from "./icons.js";

export const nodeTitle = (n) =>
  [n.Region, n.Operator, n.Name].filter(Boolean).join(" · ");
const source = (n) =>
  n.Custom
    ? "自定义"
    : n.Kind === "speedtest"
      ? "测速网"
      : n.Kind === "ustc"
        ? "中科大"
        : n.Kind === "libre"
          ? "LibreSpeed"
          : "Cloudflare";
const chooser = `<dialog id="choose" aria-labelledby="chooseTitle">
<div class="row"><h2 class="grow" id="chooseTitle">更换测速节点</h2><button id="dismiss" class="text" aria-label="关闭">${I("circle-x", 22)}</button></div>
<div class="row" id="nodeTabs"><button data-pane="list">公网节点</button><button data-pane="extra">更多地区 <span id="extraCount"></span></button><button data-pane="custom">自定义节点</button><button data-pane="pair">内网互测</button></div>
<section class="stack" id="listPane">
<div id="catalogBar">
  <div class="row">
    <div class="grow"><strong id="catalogCount"></strong><small id="catalogTime"></small></div>
    <label title="打开公网节点列表时，每 24 小时最多自动检查一次"><input id="catalogDaily" type="checkbox"> 每日自动更新</label>
    <button id="catalogReset" class="text" hidden>恢复内置</button>
    <button id="catalogRefresh">${I("refresh-cw", 15)} 更新节点</button>
  </div>
  <small id="catalogStatus" role="status"></small>
</div>
<button id="smart">${I("radar", 23)}<span class="grow">智能选择<small>优先同运营商与低延迟节点，检测下载和上传后再选择</small></span><span id="smartState"></span></button>
<div class="row" id="filters"><input class="grow" id="query" type="search" placeholder="搜索省市、节点名或地址" aria-label="搜索节点"><select id="operator" aria-label="运营商"></select><label id="onlyGood"><input type="checkbox" id="passed"> 仅看通过</label><button id="testDelay">${I("activity")} 检测可用性</button><button id="addNode" class="primary">${I("plus")} 添加节点</button></div>
<div id="nodeRows"></div><small id="nodeNotice" role="status"></small>
<div class="eduSites"><span>高校测速官网</span><button class="text" data-campus="ustc">中国科学技术大学 ↗</button><button class="text" data-campus="nju">南京大学 ↗</button><small>在浏览器打开，结果仅在官网显示</small></div></section>
<form class="stack" id="editing" hidden>
<div class="split">${field("节点名称", '<input id="newName" maxlength="48" required placeholder="如 广州机房">')}${field("测速服务", '<select id="newKind"><option value="libre">LibreSpeed</option><option value="speedtest">Speedtest 兼容服务</option></select>')}</div>
${field("服务基址", '<input id="newBase" type="url" required maxlength="512" spellcheck="false">')}
<small id="endpointHelp"></small>
<div class="split">${field("地区（选填）", '<input maxlength="48" id="newRegion">')}${field("运营商（选填）", '<input maxlength="48" id="newOperator">')}</div>
<p class="note">请使用获准测速的服务器。公网地址需使用 HTTPS，私网 IPv4 可用 HTTP。节点仅保存在本机，手动选用时才会连接。</p>
<div class="row"><button id="backToNodes" type="button">返回列表</button><button type="submit" class="primary" id="saveNode">保存并选用</button></div></form>
<section id="pairPane" hidden class="stack">
<h3>在本机接收</h3><div class="row"><select aria-label="接收地址" id="bind"></select><button id="server">启动接收</button><b id="address" class="accent"></b></div>
<p class="note">另一台电脑填写这里的地址和配对码。仅在可信内网使用，接收端需要允许 TCP 49771 入站，15 分钟后自动关闭。</p>
<h3>连接另一台电脑</h3>
<div class="row"><input id="peer" placeholder="对端内网 IPv4" aria-label="对端内网 IPv4"><input id="pairkey" placeholder="12 位配对码" aria-label="配对码" maxlength="12"><select aria-label="单向流量" id="size">${[4, 16, 64].map((n) => opt(n, n + " MiB / 方向")).join("")}</select></div>
<div><button id="usePeer" class="primary">选用内网节点</button></div>
</section>
<div id="pickerError" role="alert"></div>
</dialog>`;

export function setupPicker(el, apply) {
  el.insertAdjacentHTML("beforeend", chooser);
  const dlg = $("#choose"),
    signal = new AbortController();
  let state,
    pane = "list",
    editID = "",
    active = false,
    paired = false;
  const delays = new Map(),
    checks = new Map();
  let expanded = false,
    probeTask,
    pending = new Set();
  const stopProbe = () => {
    probeTask?.abort();
    probeTask = null;
    pending.clear();
  };
  let refreshTask;
  const refresh = $("#catalogRefresh"),
    daily = $("#catalogDaily"),
    reset = $("#catalogReset"),
    catalogStatus = $("#catalogStatus");
  dlg.onclose = () => {
    stopProbe();
    refreshTask?.abort();
  };
  for (const b of dlg.querySelectorAll("[data-campus]")) {
    b.onclick = () =>
      api("/speed-site", { ID: b.dataset.campus }, signal.signal).catch((e) => {
        if (!signal.signal.aborted) $("#pickerError").textContent = e.message;
      });
  }
  const action = (fn) => async (e) => {
    e?.preventDefault();
    $("#pickerError").textContent = "";
    try {
      await fn(e);
    } catch (err) {
      if (err.name !== "AbortError" && !signal.signal.aborted)
        $("#pickerError").textContent = err.message;
    }
  };
  function catalogInfo() {
    daily.checked = state.Daily;
    reset.hidden = !state.Updated;
    const total = state.Nodes.filter((n) => !n.Custom).length;
    $("#catalogCount").textContent =
      (state.Updated ? "在线目录" : "内置目录") + " · " + total + " 个节点";
    $("#catalogTime").textContent = state.Updated
      ? "上次同步 " + new Date(state.Updated * 1000).toLocaleString("zh-CN", { hour12: false })
      : "来源  NetDesk (GitHub) / LibreSpeed";
    catalogStatus.classList.toggle("failed", !!state.Failed);
    catalogStatus.textContent = state.Message || "";
  }
  const load = async (q, ctl = signal, sync = false) => {
    const next = await api("/speed-nodes", q, ctl.signal);
    if (signal.signal.aborted || ctl.signal.aborted) return;
    const prev = state?.Nodes.find((n) => n.ID === state.Selected);
    const selected = next.Nodes.find((n) => n.ID === next.Selected);
    state = next;
    $("#extraCount").textContent = state.Nodes.filter((n) => n.Extra).length;
    catalogInfo();
    if (sync && (paired || JSON.stringify(prev) === JSON.stringify(selected))) return;
    paired = false;
    apply(selected || { ID: "auto" });
  };
  function lockCatalog(busy) {
    for (const id of ["#nodeTabs", "#nodeRows", "#smart", "#filters"]) {
      $(id).inert = busy;
    }
    daily.disabled = reset.disabled = busy || !!probeTask;
    refresh.disabled = !!probeTask;
    refresh.innerHTML = busy
      ? I("square", 14) + " 取消更新"
      : I("refresh-cw", 15) + " 更新节点";
  }
  async function updateCatalog(op) {
    if (probeTask || refreshTask) return;
    const ctl = (refreshTask = new AbortController());
    const key = $("#query").value,
      operator = $("#operator").value,
      onlyPassed = $("#passed").checked,
      previous = state.Nodes;
    lockCatalog(true);
    catalogStatus.classList.remove("failed");
    catalogStatus.textContent = "正在同步 NetDesk 和 LibreSpeed 节点目录…";
    try {
      await load({ Op: op }, ctl, true);
      if (ctl.signal.aborted || signal.signal.aborted) return;
      if (state.Failed || !state.Message) return;
      const current = new Map(state.Nodes.map((n) => [n.ID, n]));
      for (const { ID: id, Base, Kind } of previous) {
        const node = current.get(id);
        if (!node || node.Base !== Base || node.Kind !== Kind) {
          delays.delete(id);
          checks.delete(id);
        }
      }
      switchTo(pane);
      $("#query").value = key;
      $("#passed").checked = onlyPassed;
      if ([...$("#operator").options].some((o) => o.value === operator))
        $("#operator").value = operator;
      draw();
    } catch (err) {
      catalogStatus.textContent = "";
      throw err;
    } finally {
      if (refreshTask === ctl) {
        refreshTask = null;
        if (!signal.signal.aborted) {
          if (ctl.signal.aborted) catalogStatus.textContent = "已取消更新";
          lockCatalog(false);
        }
      }
    }
  }
  refresh.onclick = action(() => {
    if (refreshTask) refreshTask.abort();
    else return updateCatalog("refresh");
  });
  reset.onclick = action(() => {
    if (confirm("恢复内置目录并关闭每日自动更新？自定义节点将保留。"))
      return updateCatalog("reset");
  });
  daily.onchange = action(async () => {
    const enabled = daily.checked;
    daily.disabled = true;
    try {
      await load({ Op: "schedule", Daily: enabled }, signal, true);
    } finally {
      daily.disabled = false;
      daily.checked = state.Daily;
    }
    if (signal.signal.aborted) return;
    if (enabled && state.Due && dlg.open && ["list", "extra"].includes(pane))
      await updateCatalog("daily");
    else catalogStatus.textContent = enabled
      ? "打开「更换测速节点」时，每 24 小时最多自动检查一次。"
      : "已关闭自动更新，当前目录仍可使用。";
  });
  const show = async (q) => {
    await load(q);
    dlg.close();
  };
  function filtered() {
    const op = $("#operator").value,
      key = $("#query").value.trim().toLowerCase();
    return state.Nodes.filter(
      (n) =>
        n.Custom === (pane === "custom") &&
        !!n.Extra === (pane === "extra") &&
        (!op || n.Operator === op) &&
        [
          nodeTitle(n),
          source(n),
          n.Base,
          n.ID,
          n.ID === "ustc" ? "中科大" : n.ID === "nuaa" ? "南航" : "",
        ]
          .join(" ")
          .toLowerCase()
          .includes(key),
    );
  }
  function passed(n) {
    return delays.get(n.ID) > 0 && checks.get(n.ID) !== "官网可达";
  }
  function draw() {
    lockCatalog(!!refreshTask);
    const all = filtered();
    const valid = all.filter(passed);
    const hideFailed =
      !expanded &&
      !probeTask &&
      pane !== "custom" &&
      all.length > 5 &&
      valid.length > 0;
    const visible = hideFailed
      ? all.filter((n) => delays.get(n.ID) !== 0)
      : all;
    const nodes = $("#passed").checked ? valid : visible;
    const priority = (n) =>
      passed(n) ? 0 : delays.get(n.ID) > 0 ? 1 : delays.get(n.ID) === 0 ? 3 : 2;
    if (!probeTask)
      nodes.sort(
        (a, b) =>
          priority(a) - priority(b) ||
          (delays.get(a.ID) || Infinity) - (delays.get(b.ID) || Infinity),
      );
    $("#smartState").textContent =
      !paired && state.Selected === "auto" ? "已选用" : "选用";
    $("#nodeRows").innerHTML =
      nodes
        .map((n) => {
          const ms = delays.get(n.ID),
            chosen = !paired && state.Selected === n.ID;
          const status = pending.has(n.ID)
            ? "检测中…"
            : checks.get(n.ID) || "未检测";
          const style = pending.has(n.ID)
            ? ""
            : ms === 0
              ? "failed"
              : passed(n)
                ? "good"
                : "";
          return `<div class="nodeItem ${chosen ? "chosen" : ""}" data-id="${esc(n.ID)}">
      <div><strong>${esc(nodeTitle(n))}</strong><small>${source(n)} · ${esc(n.Base.replace(/^https?:\/\//, ""))}</small></div>
      <button class="text delay ${style}" data-act="probe" title="单独检测该节点" ${probeTask ? "disabled" : ""}>${esc(status)}${ms > 0 && !pending.has(n.ID) ? " · " + ms.toFixed(1) + " ms" : ""}</button>
      ${n.Custom ? '<button class="text" data-act="edit">编辑</button><button class="text" data-act="delete">删除</button>' : ""}
      <button data-act="select" class="${chosen ? "primary" : ""}">${chosen ? "已选用" : "选用"}</button></div>`;
        })
        .join("") ||
      `<p class="empty">${pane === "custom" && !state.Nodes.some((n) => n.Custom) ? "尚未保存节点，点击「添加节点」开始。" : $("#passed").checked ? "暂无通过的节点，请先检测或取消筛选。" : "没有匹配的节点，请调整筛选条件。"}</p>`;
    if (!$("#passed").checked && visible.length < all.length) {
      const more = document.createElement("button");
      more.className = "text showFailed";
      more.textContent =
        "展开未通过的 " + (all.length - visible.length) + " 个节点";
      more.onclick = () => {
        expanded = true;
        draw();
      };
      $("#nodeRows").append(more);
    }
    const tested = all.filter((n) => delays.has(n.ID)).length;
    const note =
      pane === "custom"
        ? "点击「未检测」检查连接。"
        : pane === "extra"
          ? "仅手动使用。检测将连接所筛选地区的服务器并收发少量数据。"
          : "直连节点检测上下行。中科大仅检查官网能否打开。";
    $("#nodeNotice").textContent =
      `${all.length} 个节点 · 已检测 ${tested} · 通过 ${valid.length}　${note}`;
    $("#testDelay").innerHTML = probeTask
      ? I("square", 14) + " 停止检测"
      : I("activity") + " 检测可用性";
    $("#testDelay").disabled = !probeTask && !all.length;
  }
  async function station(op) {
    const s = await api(
      "/lan",
      { Op: op, IP: $("#bind").value },
      signal.signal,
    );
    if (signal.signal.aborted) return;
    active = s.Active;
    $("#bind").innerHTML = s.IPs.map((ip) => opt(ip)).join("");
    $("#bind").disabled = active;
    if (active) $("#bind").value = s.Host;
    $("#server").textContent = active ? "停止接收" : "启动接收";
    $("#address").textContent = active
      ? s.Host + " · 配对码 " + s.Key + " · " + s.Until + " 到期"
      : "";
    $("#lanOpen").textContent = active ? "内网接收中" : "内网互测";
  }
  function switchTo(name) {
    stopProbe();
    expanded = false;
    pane = name;
    $("#passed").checked = false;
    $(".eduSites").hidden = pane !== "list";
    $("#catalogBar").hidden = pane === "custom";
    $("#onlyGood").hidden = pane === "custom";
    $("#pickerError").textContent = "";
    for (const b of dlg.querySelectorAll("[data-pane]"))
      b.classList.toggle("picked", b.dataset.pane === pane);
    $("#editing").hidden = true;
    $("#pairPane").hidden = pane !== "pair";
    $("#listPane").hidden = pane === "pair";
    if (pane === "pair") {
      action(() => station("status"))();
      return;
    }
    $("#smart").hidden = pane !== "list";
    $("#testDelay").hidden = $("#operator").hidden = pane === "custom";
    $("#addNode").hidden = pane !== "custom";
    $("#query").value = "";
    const ops = [
      ...new Set(
        state.Nodes.filter(
          (n) => !n.Custom && !!n.Extra === (pane === "extra"),
        ).map((n) => n.Operator),
      ),
    ];
    $("#operator").innerHTML =
      opt("", "全部运营商") + ops.map((o) => opt(o)).join("");
    draw();
    $("#nodeRows").scrollTop = 0;
  }
  function edit(n = {}) {
    editID = n.ID || "";
    $("#editing").hidden = false;
    $("#listPane").hidden = true;
    for (const k of ["Name", "Region", "Operator", "Base", "Kind"])
      $("#new" + k).value = n[k] || (k === "Kind" ? "libre" : "");
    $("#newKind").onchange();
    $("#newName").focus();
  }
  $("#newKind").onchange = () => {
    const libre = $("#newKind").value === "libre";
    $("#newBase").placeholder = libre
      ? "https://speed.example.com/backend"
      : "https://speed.example.com:8080";
    $("#endpointHelp").textContent = libre
      ? "填写包含 empty.php 和 garbage.php 的目录。"
      : "服务需提供 /hello、/download?size=字节数 和 /upload 接口。";
  };
  const probe = async (id) => {
    if (probeTask) {
      stopProbe();
      draw();
      return;
    }
    if (!id) expanded = false;
    const ctl = (probeTask = new AbortController());
    const IDs = id ? [id] : filtered().map((n) => n.ID);
    pending = new Set(IDs);
    for (const k of IDs) {
      delays.delete(k);
      checks.delete(k);
    }
    draw();
    try {
      const res = await post(
        "/speed-probe",
        { ID: id, Extra: pane === "extra", IDs, Stream: true },
        ctl.signal,
      );
      const reader = res.body.getReader(),
        decoder = new TextDecoder();
      let buffer = "";
      while (!ctl.signal.aborted) {
        const part = await reader.read();
        if (ctl.signal.aborted || part.done) break;
        buffer += decoder.decode(part.value, { stream: true });
        const lines = buffer.split("\n");
        buffer = lines.pop();
        for (const line of lines) {
          if (!line) continue;
          const v = JSON.parse(line);
          delays.set(v.ID, v.MS);
          checks.set(v.ID, v.Status);
          pending.delete(v.ID);
        }
        draw();
      }
      if (!ctl.signal.aborted && pending.size)
        throw Error("检测未完成，可重试未检测的节点。");
    } finally {
      if (probeTask === ctl) {
        stopProbe();
        draw();
      }
    }
  };
  $("#testDelay").onclick = action(() => probe(""));
  $("#nodeRows").onclick = action(async (e) => {
    const b = e.target.closest("button");
    if (!b?.dataset.act) return;
    const ID = b.closest("[data-id]").dataset.id,
      n = state.Nodes.find((n) => n.ID === ID);
    switch (b.dataset.act) {
      case "probe":
        await probe(ID);
        break;
      case "edit":
        edit(n);
        break;
      case "select":
        await show({ Op: "select", ID });
        break;
      case "delete":
        if (b.textContent !== "确认删除") {
          b.textContent = "确认删除";
          setTimeout(() => (b.textContent = "删除"), 3000);
          return;
        }
        await load({ Op: "delete", ID });
        delays.delete(ID);
        checks.delete(ID);
        draw();
    }
  });
  $("#passed").onchange = $("#query").oninput = $("#operator").onchange = draw;
  $("#dismiss").onclick = () => dlg.close();
  $("#smart").onclick = action(() => show({ Op: "select", ID: "auto" }));
  $("#addNode").onclick = () => edit();
  $("#backToNodes").onclick = () => switchTo("custom");
  $("#editing").onsubmit = action(async () => {
    const Node = {};
    for (const k of ["Name", "Region", "Operator", "Base", "Kind"])
      Node[k] = $("#new" + k).value.trim();
    delays.delete(editID);
    checks.delete(editID);
    await show({ Op: "save", ID: editID, Node });
  });
  $("#server").onclick = action(() => station(active ? "stop" : "start"));
  const updateReceiver = () => {
    if (active || pane === "pair") action(() => station("status"))();
  };
  const timer = setInterval(() => {
    if (active) updateReceiver();
  }, 15000);
  action(() => station("status"))();
  $("#usePeer").onclick = action(() => {
    const IP = $("#peer").value.trim(),
      Key = $("#pairkey").value.trim();
    if (!IP || Key.length !== 12)
      throw Error("请填写对端内网地址和 12 位配对码");
    paired = true;
    apply({
      ID: "lan",
      IP,
      Key,
      Size: +$("#size").value,
      Name: "内网互测",
      Base: IP + ":49771",
    });
    dlg.close();
  });
  for (const b of dlg.querySelectorAll("[data-pane]"))
    b.onclick = () => switchTo(b.dataset.pane);
  const open = (name) => {
    switchTo(
      name === "list" &&
        state.Nodes.some((n) => n.ID === state.Selected && n.Extra)
        ? "extra"
        : name,
    );
    dlg.showModal();
    if (name === "list" && state.Daily && (state.Due || Date.now() >= state.NextCheck * 1000))
      action(() => updateCatalog("daily"))();
  };
  $("#changeNode").onclick = () => open("list");
  $("#lanOpen").onclick = () => open("pair");
  $("#customOpen").onclick = () => open("custom");
  load({}).catch((e) => {
    if (!signal.signal.aborted) $("#meterStatus").textContent = e.message;
  });
  return {
    measured: (results) => {
      for (const [id, ms] of Object.entries(results)) {
        delays.set(id, ms);
        checks.set(
          id,
          ms <= 0 ? "未通过" : id === "ustc" ? "官网可达" : "双向通过",
        );
      }
    },
    finished: (id, ok, ms) => {
      if (!id || id === "lan") return;
      delays.set(id, ok ? Math.max(ms || 0, 0.01) : 0);
      checks.set(id, ok ? "测速完成" : "测速失败");
    },
    close: () => {
      stopProbe();
      refreshTask?.abort();
      dlg.onclose = null;
      clearInterval(timer);
      signal.abort();
      dlg.close();
    },
  };
}
