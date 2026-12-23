import {
  $,
  api,
  esc,
  toast,
  field,
  opt,
  busy,
  cells,
  table,
  xlsx,
  date,
} from "./lib.js";
const defaults = {
  HTTP: 8080,
  FTP: 2121,
  TFTP: 1069,
  Syslog: 5514,
  DHCP: 67,
  RADIUS: 1812,
};
const help = {
  HTTP: "浏览器访问 http://本机地址:端口/，开启写入后支持网页上传和 HTTP PUT。无密码、未加密。",
  FTP: "被动模式，上传使用 STOR。账号与文件使用明文传输，请使用独立临时账号。服务另用 8 个被动数据端口。",
  TFTP: "使用 octet 模式、512 字节块，按相对路径上传或下载，例如 firmware/router.bin。协议不提供目录浏览或身份验证，单文件须小于约 32 MiB。",
  Syslog:
    "按来源 IPv4 接收 UDP 日志，每条标注发送方 IP。保留最近 300 条，各服务共享日志区。单条最多 1024 字节。",
  DHCP: "仅供断开生产网络的独立实验网使用。监听所有接口 UDP 67，仅分配所选私网内的空闲 IPv4，租期 10 分钟。首次申请通常来自 0.0.0.0，按租约 IP 和可选 MAC 限制。不会下发默认路由或 DNS。",
  RADIUS:
    "按 RADIUS 客户端的来源 IPv4 过滤，共用一个密钥和一个 PAP 测试账号。客户端须携带 Message-Authenticator。请勿复用真实账号或密码。密钥仅在服务运行期间保留。",
};
const shareModes = {
  read: ["只读", "浏览和下载"],
  write: ["仅上传", "禁止浏览和下载"],
  both: ["读写", "上传和下载"],
};
function permissionSummary(p) {
  return (
    shareModes[p.Permission][0] +
    (p.Permission === "read"
      ? ""
      : p.Overwrite
        ? " · 允许覆盖同名文件"
        : " · 仅新增文件")
  );
}
function permissions(active, kind) {
  const area = $("#svcPermissions");
  area.innerHTML = `<div class="row"><b>读写权限</b>${active ? '<span class="badge ok">当前 · ' + permissionSummary(active) + "</span>" : "<small>默认只读</small>"}</div>
 <div class="svc-modes">${Object.entries(shareModes)
   .map(
     ([id, [title, desc]]) =>
       `<label><input type="radio" name="sharePermission" value="${id}" ${id === (active?.Permission || "read") ? "checked" : ""}><span><b>${title}</b><small>${kind === "TFTP" && id === "read" ? "仅允许下载" : desc}</small></span></label>`,
   )
   .join("")}</div>
 <div class="row"><label id="svcOverwriteRow"><input type="checkbox" id="svcOverwrite" ${active?.Overwrite ? "checked" : ""}> 允许覆盖同名文件</label><small class="grow" id="svcWriteHint"></small>
 ${active ? '<button class="primary" id="svcApply">应用权限</button>' : ""}</div>`;
  const mode = () => area.querySelector("input[type=radio]:checked").value;
  const directory = () =>
    active ? active.Directory : $("#svcMode").value === "directory";
  const overwrite = $("#svcOverwrite"),
    apply = $("#svcApply");
  const sync = () => {
    const writing = mode() !== "read";
    if (!writing) overwrite.checked = false;
    $("#svcOverwriteRow").hidden = !writing;
    const hint = $("#svcWriteHint");
    hint.textContent = !writing
      ? "客户端无法写入或覆盖文件。"
      : (directory()
          ? overwrite.checked
            ? "同名文件会被替换，请先备份。"
            : "可写入现有目录，遇到同名文件时拒绝上传。"
          : "单文件仅可上传同名文件，需勾选允许覆盖。") +
        (kind === "TFTP"
          ? " 文件须小于 65535 × 512 字节。"
          : " 单个文件最大 2 GiB。");
    hint.classList.toggle(
      "svc-caution",
      writing && (overwrite.checked || !directory()),
    );
    if (apply)
      apply.disabled =
        mode() === active.Permission && overwrite.checked === active.Overwrite;
  };
  area.onchange = sync;
  if (!active)
    $("#svcMode").addEventListener("change", () => {
      overwrite.checked = false;
      sync();
    });
  sync();
  return () => {
    if (!directory() && mode() !== "read" && !overwrite.checked)
      throw Error("单文件共享只能写回原文件，请勾选允许覆盖或改为目录共享。");
    return { Permission: mode(), Overwrite: overwrite.checked };
  };
}
function leaseSummary(config) {
  if (config.Access === "all")
    return `全部 IP · 地址池 ${config.Lease} 至 ${config.LeaseEnd}`;
  const ips = config.Lease.split(/[\s,，;；]+/).filter(Boolean);
  if (!config.MAC) return "允许租约 · " + ips.join(", ") + "（未绑定 MAC）";
  const macs = config.MAC.split(/[\s,，;；]+/).filter(Boolean);
  return ips.map((ip, i) => macs[i] + " → " + ip).join("，");
}

export function servicePanel(el, info, focus) {
  el.innerHTML = `<div class="card stack"><div class="row between"><h3>服务控制</h3><small>手动启动 · 托盘继续运行 · 退出自动停止</small></div><div id="svcPending" class="banner warn" hidden><span></span> <button id="svcRetry">重试撤销</button></div><div class="op-services" id="svcTabs"></div><div id="svcForm" class="stack"></div></div>
 <div class="card stack"><div class="row"><h3>实时客户端</h3><span class="badge ok" id="svcCount"></span><span class="grow"></span><input type="search" id="svcSearch" maxlength="128" placeholder="客户端 IP / 端口 / MAC" aria-label="搜索客户端"><select id="svcFilter" aria-label="筛选服务"><option value="">全部服务</option>${Object.keys(
   defaults,
 )
   .map((k) => opt(k))
   .join(
     "",
   )}</select><button data-go="history" data-focus="clients">连接历史</button></div>
 <small>TCP 显示当前连接，UDP 显示最近 60 秒的来源。每秒刷新，历史仅保存连接信息和动作摘要。</small>
 <div class="banner warn" id="svcWarning" hidden>客户端数量超过显示上限或写入失败，记录可能不完整。</div>
 <div class="op-logs" id="svcVisitors"></div></div>
 <div class="card stack"><div class="row"><h3 class="grow">运行日志</h3><button id="svcSave">导出</button><button id="svcClear">清空日志</button></div><div class="op-logs" id="svcLogs"></div></div>`;
  const tabs = $("#svcTabs"),
    form = $("#svcForm"),
    logs = $("#svcLogs"),
    pending = $("#svcPending");
  let kind = Object.hasOwn(defaults, focus) ? focus : "HTTP",
    state,
    closed = false,
    timer,
    seq = 0,
    changing = false;
  const text = (k, label, value = "", type = "text") =>
    field(
      label,
      `<input autocomplete="off" id="svc${k}" type="${type}" value="${esc(value)}">`,
    );
  function render() {
    tabs.innerHTML = Object.keys(defaults)
      .map(
        (k) =>
          `<button data-kind="${k}" class="${k === kind ? "primary" : ""}">${k}${state.Active[k] ? " ●" : ""}</button>`,
      )
      .join("");
    const a = state.Active[kind],
      dhcp = kind === "DHCP",
      file = ["HTTP", "FTP", "TFTP"].includes(kind);
    const ips = [...new Set(["127.0.0.1", ...state.IPs])].filter(
      (ip) => !dhcp || !ip.startsWith("127."),
    );
    const desc = `<p class="note">${help[kind]}</p>`;
    let selection;
    if (a) {
      const endpoint =
        kind === "HTTP" ? `http://${a.IP}:${a.Port}/` : `${a.IP}:${a.Port}`;
      form.innerHTML =
        desc +
        `<div class="row"><span class="badge ok">运行中</span><b class="grow">${esc(endpoint)}</b><button class="danger" id="svcStop">停止 ${kind}</button></div>
 <div class="share-status">${a.File ? "<b>" + (a.Directory ? "共享目录" : "共享文件") + "</b> " + esc(a.File) + "<br>" : ""}${esc(dhcp ? leaseSummary(a) : "允许访问 · " + (a.Peer === "*" ? "全部 IP" : a.Peer))}${a.Firewall ? "<br>" + esc(a.Firewall) : ""}</div>` +
        (file ? '<div id="svcPermissions"></div>' : "");
      if (file) {
        const selection = permissions(a, kind);
        $("#svcApply").onclick = async () => {
          const policy = selection();
          const target = a.Peer === "*" ? "全部 IP" : a.Peer;
          if (
            !confirm(
              `修改 ${kind} 共享权限？\n${endpoint} · ${a.File}\n允许访问 · ${target}\n${permissionSummary(a)} → ${permissionSummary(policy)}\n新请求立即生效。正在上传的文件需要重新传输，已开始的下载可继续。`,
            )
          )
            return;
          await refresh({
            Op: "permission",
            Kind: kind,
            Confirm: true,
            ...policy,
          });
          if (!closed) toast("共享权限已更新");
        };
      }
      $("#svcStop").onclick = busy($("#svcStop"), () =>
        refresh({ Op: "stop", Kind: kind }),
      );
      return;
    }
    form.innerHTML =
      desc +
      `<div class="row op-row">
 ${field(dhcp ? "服务端私网 IP" : "绑定地址", `<select id="svcBind">${ips.map((ip) => opt(ip, ip + (ip.startsWith("127.") ? " · 仅本机" : ""))).join("")}</select>`)}
 ${text("Port", (["HTTP", "FTP"].includes(kind) ? "TCP" : "UDP") + " 端口", defaults[kind], "number")}
 ${field(dhcp ? "允许的客户端 · 按租约 IP" : "允许的客户端", '<select id="svcAccess"><option value="one">单个 IP</option><option value="many">多个 IP</option><option value="all">全部 IP</option></select>')}
 </div>
 <div id="svcClients" class="stack"></div>
 ${
   file
     ? `<div class="row op-row">
 ${field("共享类型", '<select id="svcMode"><option value="file">单个文件</option><option value="directory">整个目录</option></select>')}
 <label class="field grow"><span>共享路径</span><input id="svcFile" placeholder="填写绝对路径或点击右侧选择" autocomplete="off"></label><button id="svcPick">选择文件</button></div>
 <small id="svcScope"></small>
 <div id="svcPermissions"></div>
 <div class="share-policy"><label><input type="checkbox" id="svcAuto" checked> 启动时自动放行防火墙，停止时撤销临时规则</label><small id="svcPolicy"></small></div>`
     : ""
 }
 ${kind === "FTP" || kind === "RADIUS" ? `<div class="row">${text("User", "临时账号", "netdesk")}${text("Password", "测试密码 · 至少 8 字节", "", "password")}${kind === "RADIUS" ? text("Secret", "共享密钥 · 至少 16 字节", "", "password") : ""}</div>` : ""}
 ${dhcp ? '<label><input type="checkbox" id="svcIsolated"> 已确认仅连接隔离测试网，所有租约地址均空闲且无其他 DHCP 服务</label>' : ""}
 <div class="row"><button id="svcStart" class="primary">启动 ${kind}</button><span class="muted">${file ? "仅在可信网络共享，建议指定客户端 IP" : "不自动开放防火墙端口"}</span></div>`;
    const bind = $("#svcBind");
    const loop = () => bind.value.startsWith("127.");
    if (dhcp) $("#svcPort").disabled = true;
    const access = $("#svcAccess");
    const controls = $("#svcClients");
    const clients = () => {
      const many = access.value === "many";
      const all = access.value === "all";
      const list = (key, label, example, value = "") =>
        field(
          label,
          `<textarea id="svc${key}" rows="3" placeholder="${example}">${value}</textarea>`,
        );
      if (dhcp) {
        $("#svcIsolated").checked = false;
        if (all) {
          controls.innerHTML = `<div class="row op-row">${text("Lease", "地址池起始 IPv4")}${text("LeaseEnd", "地址池结束 IPv4")}</div>
            <div class="banner warn">允许任意直连客户端申请地址。只分配上述范围内的空闲 IPv4，含首尾，最多 256 个。</div>`;
        } else {
          const leases = many
            ? list(
                "Lease",
                "允许的租约 IPv4 · 最多 256 个",
                "192.168.1.10, 192.168.1.20",
              )
            : text("Lease", "允许的租约 IPv4");
          const macs = many
            ? list(
                "MAC",
                "绑定 MAC · 可选，按 IP 顺序填写",
                "02:00:00:00:00:01, 02:00:00:00:00:02",
              )
            : text("MAC", "绑定 MAC · 可选");
          controls.innerHTML = `<div class="row op-row">${leases}${macs}</div>
            <small>${many ? "用逗号、空格或换行分隔。填写 MAC 时须与 IP 一一对应。" : ""}未绑定 MAC 时，任意直连设备都能申请所列地址。</small>`;
        }
        return;
      }
      const peer = loop() ? "127.0.0.1" : "";
      if (all) {
        const warning = file
          ? "所有能访问所选地址的 IPv4 客户端均可连接，请核对共享内容。"
          : kind === "RADIUS"
            ? "允许所有可达的 IPv4 来源发起认证。仍须校验共享密钥、Message-Authenticator 和测试账号。"
            : "接收所有能到达所选地址和端口的 IPv4 来源日志。UDP 无身份验证，请仅在可信网络使用。";
        controls.innerHTML = `<div class="banner warn">${warning}</div>`;
      } else {
        controls.innerHTML = many
          ? list(
              "Peer",
              "客户端 IPv4 · 最多 256 个，逗号、空格或换行分隔",
              "192.168.1.10, 192.168.1.20",
              peer,
            )
          : text("Peer", "允许的客户端 IPv4", peer);
      }
    };
    bind.addEventListener("change", clients);
    access.onchange = clients;
    clients();
    if (file) {
      selection = permissions(null, kind);
      const mode = $("#svcMode"),
        path = $("#svcFile"),
        pick = $("#svcPick"),
        auto = $("#svcAuto"),
        scope = $("#svcScope");
      const policy = () => {
        auto.disabled = loop();
        $("#svcPolicy").textContent = loop()
          ? "当前仅限本机访问，无需修改防火墙。选择私网地址后可供其他设备访问。"
          : !auto.checked
            ? "请自行配置入站规则，应用不会自动更改防火墙。"
            : info.OS === "darwin"
              ? "需要管理员授权。仅在 PF 已开启时添加临时规则，系统应用防火墙可能另行提示。"
              : "需要管理员授权。规则仅用于本程序、指定地址、客户端和端口，适用于所有网络配置文件。";
      };
      const updateMode = () => {
        const directory = mode.value === "directory";
        pick.textContent = directory ? "选择目录" : "选择文件";
        scope.textContent = directory
          ? "包含子目录和后续新增的普通文件。跳过以点开头的项目和符号链接。"
          : "仅共享指定的单个普通文件。";
      };
      bind.addEventListener("change", policy);
      auto.onchange = policy;
      mode.onchange = () => {
        path.value = "";
        updateMode();
      };
      pick.onclick = busy(pick, async () => {
        const directory = mode.value === "directory";
        const value = await api("/share-picker", { Directory: directory });
        if (value && directory === (mode.value === "directory"))
          path.value = value;
      });
      policy();
      updateMode();
    }
    $("#svcStart").onclick = busy($("#svcStart"), async () => {
      const q = {
        Op: "start",
        Kind: kind,
        Confirm: true,
        Isolated: !!$("#svcIsolated")?.checked,
      };
      for (const k of [
        "Bind",
        "Port",
        "Peer",
        "File",
        "User",
        "Password",
        "Secret",
        "MAC",
        "Lease",
        "LeaseEnd",
      ]) {
        const v = $("#svc" + k)?.value || "";
        q[k] =
          k === "Port"
            ? Number(v)
            : ["Password", "Secret"].includes(k)
              ? v
              : v.trim();
      }
      if (dhcp && !q.Isolated) throw Error("请核实隔离环境");
      if (file) {
        Object.assign(q, selection());
        q.ShareMode = $("#svcMode").value;
        q.ManualFirewall = !$("#svcAuto").checked;
        if (!q.File) throw Error("请指定共享路径");
      }
      if (dhcp) {
        q.Access = access.value;
        if (!q.Bind) throw Error("请选择本机私网地址");
        if (q.Access === "all") {
          if (!q.Lease || !q.LeaseEnd)
            throw Error("请填写地址池起始和结束 IPv4");
        } else {
          const count = (raw) =>
            raw.split(/[\s,，;；]+/).filter(Boolean).length;
          const n = count(q.Lease);
          if (!n || n > 256 || (q.Access === "one" && n !== 1))
            throw Error("请按所选范围填写租约 IP，最多 256 个");
          if (q.MAC && count(q.MAC) !== n) throw Error("MAC 和 IP 数量须一致");
        }
      } else {
        if (access.value === "all") q.Peer = "*";
        else if (
          !q.Peer ||
          q.Peer.includes("*") ||
          (access.value === "one" && /[\s,，;；]/.test(q.Peer))
        )
          throw Error("请检查允许的客户端地址和访问范围");
      }
      const scope = dhcp
        ? `所有接口 UDP 67，服务端 ${q.Bind}\n${leaseSummary(q)}`
        : `${q.Bind}:${q.Port}，允许 ${q.Peer === "*" ? "全部 IP" : q.Peer}`;
      const sharing = file
        ? `\n${q.ShareMode === "directory" ? "整个目录及子目录" : "单个文件"} · ${q.File}\n权限 · ${permissionSummary(q)}\n${$("#svcPolicy").textContent}${!loop() && !q.ManualFirewall ? " 启动后自动放行，停止后撤销。" : ""}`
        : "";
      if (confirm(`启动 ${kind} 服务？\n${scope}${sharing}\n${help[kind]}`))
        await refresh(q);
    });
  }
  tabs.onclick = (e) => {
    const k = e.target.closest("button")?.dataset.kind;
    if (k && !changing) {
      kind = k;
      render();
    }
  };
  let previousTable = "";
  function visitors() {
    const search = $("#svcSearch").value.trim().toLowerCase();
    const filter = $("#svcFilter").value;
    const rows = (state?.Visitors || [])
      .filter(
        (x) =>
          (!filter || x.Kind === filter) &&
          (!search ||
            x.Peer.toLowerCase().includes(search) ||
            (x.Kind === "DHCP" && x.Action.includes(search))),
      )
      .sort(
        (a, b) =>
          b.Last - a.Last ||
          a.Kind.localeCompare(b.Kind) ||
          a.Peer.localeCompare(b.Peer),
      );
    const tcp = rows.filter((x) => x.TCP).length;
    $("#svcCount").textContent = `在线 ${tcp} · 近期 UDP ${rows.length - tcp}`;
    $("#svcWarning").hidden = !state?.Warning;
    const node = $("#svcVisitors");
    const html = table(
      [
        "服务",
        "客户端 IP 与端口",
        "状态",
        "首次活动",
        "最近活动",
        "次数",
        "最后动作",
        "本机地址",
      ],
      rows
        .map((x) =>
          cells([
            x.Kind,
            x.Peer,
            x.TCP ? "已连接" : "近期活动",
            date(x.First),
            date(x.Last),
            x.Count,
            x.Action,
            x.Local,
          ]),
        )
        .join(""),
      search || filter ? "没有匹配的客户端" : "暂无在线连接或近期活动",
    );
    if (previousTable === html) return;
    const old = node.firstElementChild;
    node.innerHTML = html;
    node.firstElementChild.scrollTop = old?.scrollTop || 0;
    node.firstElementChild.scrollLeft = old?.scrollLeft || 0;
    previousTable = html;
  }
  $("#svcFilter").onchange = visitors;
  $("#svcSearch").oninput = visitors;
  async function refresh(q = { Op: "state" }) {
    if (changing) return;
    clearTimeout(timer);
    const i = ++seq;
    changing = q.Op !== "state";
    try {
      const d = await api("/services", q);
      if (closed || seq !== i) return;
      pending.hidden = !d.Pending;
      pending.querySelector("span").textContent =
        `有 ${d.Pending} 条共享防火墙规则待撤销，请授权清理。`;
      const redraw =
        !state || JSON.stringify(d.Active) !== JSON.stringify(state.Active);
      state = d;
      if (redraw) render();
      visitors();
      logs.innerHTML = table(
        ["时间", "服务", "消息"],
        [...(state.Logs || [])].reverse().map(cells).join(""),
        "暂无服务消息",
      );
    } finally {
      if (seq === i) {
        changing = false;
        if (!closed) timer = setTimeout(() => refresh(), 1000);
      }
    }
  }
  $("#svcRetry").onclick = busy($("#svcRetry"), () => refresh({ Op: "retry" }));
  $("#svcClear").onclick = busy($("#svcClear"), async () => {
    if (confirm("清空本次会话的所有服务日志？")) await refresh({ Op: "clear" });
  });
  $("#svcSave").onclick = () =>
    xlsx([["时间", "服务", "消息"], ...(state?.Logs || [])], "服务日志");
  refresh();
  return () => {
    closed = true;
    clearTimeout(timer);
  };
}
