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
import { servicePanel } from "./services.js";
import { linux } from "./linux.js";
const button = (id, label, css = "") =>
  `<button id="${id}" class="${css}">${label}</button>`;
const input = (id, value = "", type = "text") =>
  `<input id="${id}" value="${esc(value)}" type="${type}">`;
const action = (id, fn) => {
  const b = $("#" + id);
  b.onclick = busy(b, fn);
};
function result(dest, title, cols, rows, note = "") {
  dest.innerHTML = `<div class="card stack"><div class="row"><h3 class="grow">${esc(title)} · ${rows.length}</h3><button class="op-export">导出 Excel</button></div>${note ? `<p class="note">${esc(note)}</p>` : ""}${table(cols, rows.map(cells).join(""))}</div>`;
  let b = dest.querySelector(".op-export");
  b.disabled = !rows.length;
  b.onclick = busy(b, () => xlsx([cols, ...rows], title));
}
export function planning(el, original) {
  el.innerHTML = `<div class="row op-tabs">${["子网划分", "IPv4 / IPv6 路由汇总", "反掩码计算", "VLAN 规划"].map((s, i) => button("plan" + i, s)).join("")}</div><div class="stack" id="planBody"></div>`;
  const body = $("#planBody");
  function select(i) {
    document
      .querySelectorAll(".op-tabs button")
      .forEach((b, j) => b.classList.toggle("primary", i === j));
    if (i === 0) return original();
    const op = ["", "routes", "mask", "vlan"][i];
    const description = [
      "",
      "每行一条 CIDR，自动校正网络地址、去重、移除被覆盖路由并合并相邻前缀。只汇总下一跳及策略相同的路由。",
      "输入连续子网掩码或前缀长度，计算 ACL 使用的 IPv4 反掩码。",
      "每行填写区域名和设备数，用空格或逗号分隔。VLAN ID 按输入顺序编号，子网按需求从大到小分配，扣除网络和广播地址。",
    ][i];
    body.innerHTML = `<div class="card stack"><p class="note">${description}</p>
 ${i === 3 ? `<div class="row op-row">${field("母网段", input("base", "192.168.10.0/24"))}${field("起始 VLAN ID", input("first", 10, "number"))}<label><input type="checkbox" id="gateway" checked> 各区预留一个网关</label></div>` : ""}
 ${i === 2 ? field("子网掩码或前缀", input("planText", "255.255.255.0")) : `<textarea rows="5" id="planText">${i === 1 ? "10.0.0.0/25\n10.0.0.128/25\n2001:db8::/65\n2001:db8:0:0:8000::/65" : "办公区 100\n生产区 60\n访客区 28\n管理区 12"}</textarea>`}
 <div>${button("planRun", ["", "汇总路由", "计算反掩码", "生成分配表"][i], "primary")}</div></div><div id="planned"></div>`;
    const dest = $("#planned");
    action("planRun", async () => {
      dest.textContent = "";
      const Text = $("#planText").value;
      const data = await api("/plan", {
        Op: op,
        Text,
        Base: $("#base")?.value,
        First: Number($("#first")?.value),
        Gateway: $("#gateway")?.checked,
      });
      if (i === 2) dest.innerHTML = `<div class="card">${kv(data)}</div>`;
      if (i === 1)
        result(
          dest,
          "路由汇总",
          ["类型", "汇总后网络", "前缀长度"],
          data.map((p) => [
            p.includes(":") ? "IPv6" : "IPv4",
            p,
            p.split("/")[1],
          ]),
          "原始路由 " +
            Text.trim().split(/[\s,，]+/).length +
            " 条 · 未扩大覆盖范围",
        );
      if (i === 3)
        result(
          dest,
          "VLAN 分配",
          [
            "区域",
            "VLAN ID",
            "需求",
            "网段",
            "掩码",
            "网关",
            "首个设备 IP",
            "末个设备 IP",
            "广播",
            "可增加设备",
          ],
          data,
        );
    });
    $("#planRun").click();
  }
  document
    .querySelectorAll(".op-tabs button")
    .forEach((b, i) => (b.onclick = () => select(i)));
  select(0);
}
function addresses(el) {
  el.innerHTML = `<div class="card stack"><div class="row"><input class="grow" placeholder="IPv4 或 IPv6" id="checkIP" value="192.168.1.1">${button("classify", "本地查询", "primary")}${button("ipOnline", "查询公网归属")}</div><small>本地查询按地址范围分类，无法判断互联网可达性。仅点击公网归属时向 ipwho.is 发送公网地址。</small><div id="ipResult"></div></div><div class="row"><h3 class="grow">本机网卡</h3>${button("reloadNIC", "刷新")}</div><div id="addrList"></div>`;
  const dest = $("#addrList"),
    out = $("#ipResult");
  action("reloadNIC", async () =>
    result(
      dest,
      "网卡地址",
      ["网卡", "状态", "地址 / 前缀", "分类", "MAC"],
      (await api("/addresses")) || [],
    ),
  );
  $("#reloadNIC").click();
  for (let b of ["classify", "ipOnline"])
    action(b, async () => {
      const Text = $("#checkIP").value.trim();
      out.textContent = "";
      if (!Text) throw Error("请填写 IP 地址");
      const q = await api("/plan", { Op: "ip", Text });
      if (b === "ipOnline") {
        if (q["地址类型"] !== "公网") throw Error("只支持公网地址归属查询");
        Object.assign(q, await api("/tool", { ID: "public", Target: Text }));
      }
      out.innerHTML = kv(q);
    });
  $("#classify").click();
}
function wifi(el) {
  el.innerHTML = `<div class="card stack"><div class="row"><h3 class="grow">无线环境</h3>${button("wifiRun", "分析附近 Wi-Fi", "primary")}</div><small id="wifiNote">由系统无线网卡读取附近网络，可能需要系统位置权限。</small><div id="wifiNow"></div></div><div id="bands" class="op-band"></div><div id="wlist"></div>`;
  const dest = $("#wlist"),
    note = $("#wifiNote"),
    now = $("#wifiNow"),
    bands = $("#bands");
  const wifiButton = $("#wifiRun");
  el.activity = () =>
    wifiButton.disabled ? { target: "附近无线网络", detail: "正在读取" } : null;
  action("wifiRun", async () => {
    note.textContent = "正在读取无线网卡…";
    const d = await api("/wifi");
    note.textContent = d.Note;
    now.innerHTML =
      `<div class="op-pre">${esc(d.Current || "未获取到当前连接")}</div>` +
      (d.Raw
        ? `<details><summary>系统扫描输出</summary><pre class="op-pre">${esc(d.Raw)}</pre></details>`
        : "");
    let rows = d.Rows || [],
      counts = {};
    for (const r of rows) {
      const k = r[2] + " · 信道 " + r[3];
      counts[k] = (counts[k] || 0) + 1;
    }
    bands.innerHTML = Object.entries(counts)
      .sort((a, b) => b[1] - a[1])
      .map(
        ([k, n]) =>
          `<div><small>${esc(k)}</small><strong>${n} 个接入点</strong><progress max="${rows.length}" value="${n}"></progress></div>`,
      )
      .join("");
    result(
      dest,
      "无线接入点",
      ["SSID", "BSSID", "频带", "信道", "信号", "噪声", "质量参考"],
      rows
        .sort((a, b) => parseInt(b[4]) - parseInt(a[4]))
        .map((r) => {
          const pc = String(r[4]).includes("%"),
            v = parseInt(r[4]);
          return [
            ...r,
            !Number.isFinite(v) || (!pc && v === 0)
              ? "—"
              : v >= (pc ? 75 : -60)
                ? "强"
                : v >= (pc ? 45 : -75)
                  ? "中"
                  : "弱",
          ];
        }),
      "同信道接入点数量只反映附近网络分布，不能直接推断信道利用率。",
    );
  });
}
function firewall(el, info) {
  const mac = info.OS === "darwin";
  const note = mac
    ? "macOS 使用已开启的 PF，临时放行来自 IPv4 私网的入站请求。仅修改所选端口的 NetDesk 子锚点，重启或重载 PF 后可能失效。系统应用防火墙仍会生效。"
    : "Windows 在专用网络中放行来自本地子网的入站请求。规则存入 NetDesk 组，重启后保留。";
  el.innerHTML = `<div class="card stack"><h3>入站规则</h3><p class="note">${note}</p><div class="row op-row">${field("常用端口", '<select id="fwPort"></select>')}${button("allow", "添加开放规则", "primary")}${button("remove", "撤销该规则")}</div><small>操作将请求系统管理员授权。只能撤销此工具创建的对应端口规则，不会关闭防火墙。请在使用后撤销不再需要的规则。</small><div id="fwStatus"></div></div>`;
  const sel = $("#fwPort"),
    status = $("#fwStatus");
  api("/firewall", { Op: "list" }).then(
    (m) =>
      (sel.innerHTML = Object.entries(m)
        .map(([k, v]) => opt(k, k + " · " + v))
        .join("")),
  );
  for (const Op of ["allow", "remove"])
    action(Op, async () => {
      const Rule = sel.value,
        op = Op === "allow" ? "添加" : "撤销";
      if (!Rule || !confirm(`确认${op} ${Rule} 入站规则？\n${note}`)) return;
      status.textContent = "";
      await api("/firewall", { Op, Rule, Confirm: true });
      status.textContent = `已${op} ${Rule} 规则，请核对系统策略和应用监听状态。`;
    });
}
export const operations = {
  services: servicePanel,
  linux,
  addresses,
  wifi,
  firewall,
  link,
  inspect: (el) => inspect(el, false),
  hosts: (el) => inspect(el, true),
};

function inspect(el, hosts) {
  el.innerHTML = `<div class="card stack"><div class="row op-row">
 ${field(hosts ? "直连 IPv4 及前缀" : "单台设备 IPv4", input("inspectHost", hosts ? "127.0.0.1/32" : "127.0.0.1"))}
 ${hosts ? "" : field("TCP 端口 · 逗号分隔", input("inspectPorts", "22,80,443,8080"))}
 ${button("inspectStart", "开始扫描", "primary")}${button("inspectStop", "停止")}</div>
 <label><input type="checkbox" id="authorized"> 我有权巡检该设备或网段</label>
 <small>仅限本机或直连私网。${hosts ? "支持 /24 至 /32，未响应 ICMP 的主机也可能在线。" : "每次最多检查 32 个指定端口，结果反映当前 TCP 连接情况。"}</small></div>
 <div id="inspectResults"></div>
 ${hosts ? `<div class="card stack"><div class="row"><h3 class="grow">IP 冲突检测</h3>${button("arpRefresh", "读取 ARP")}${button("arpWatch", "连续观察")}</div><p class="note">记录本页观察到的同一接口、同一 IPv4 对应的不同 MAC。主备切换、租约更新和代理 ARP 也会产生变化。未观察到变化不能排除冲突。</p><div id="arpResults"></div></div>` : ""}`;
  const dest = $("#inspectResults"),
    stop = $("#inspectStop");
  let ctl,
    timer,
    closed = false;
  let scanTarget = "";
  el.activity = () =>
    !stop.disabled
      ? { target: scanTarget, detail: timer ? "巡检及 ARP 观察" : "正在巡检" }
      : timer
        ? { target: "IP 冲突检测", detail: "持续观察 ARP" }
        : null;
  stop.disabled = true;
  stop.onclick = () => {
    ctl?.abort();
    dest.textContent = "巡检已停止";
  };
  action("inspectStart", async () => {
    if (!$("#authorized").checked) throw Error("请先确认巡检授权");
    const q = {
      Op: hosts ? "hosts" : "ports",
      Host: $("#inspectHost").value.trim(),
      Ports: $("#inspectPorts")?.value,
      Authorized: true,
    };
    scanTarget = q.Host;
    stop.disabled = false;
    ctl = new AbortController();
    dest.textContent = "正在巡检…";
    try {
      const d = await api("/inspect", q, ctl.signal);
      if (closed) return;
      const success = d.filter((r) => r[5]);
      const draw = (only) => {
        const rows = (only ? success : d).map((r) => [
          r[0],
          hosts ? "ICMP" : "TCP/" + r[2],
          r[3],
          r[4],
        ]);
        result(
          dest,
          hosts ? "主机发现" : "端口状态",
          ["IP", "项目", "结果", "耗时 ms"],
          rows,
          `共检查 ${d.length} 项 · ${hosts ? "收到应答" : "连接成功"} ${success.length} 项`,
        );
        let b = document.createElement("button");
        b.textContent = only ? "显示全部" : "仅看成功";
        b.onclick = () => draw(!only);
        dest.querySelector(".row").append(b);
      };
      draw(false);
      if (hosts) await arp();
    } catch (e) {
      if (e.name !== "AbortError") dest.textContent = e.message;
    } finally {
      stop.disabled = true;
    }
  });
  const map = new Map(),
    arpDest = $("#arpResults");
  let reading = false;
  async function arp() {
    if (reading || closed) return;
    reading = true;
    try {
      const [{ text }, local] = await Promise.all([
        api("/diag/run", { ID: "arp" }),
        api("/addresses"),
      ]);
      if (closed) return;
      const add = (nic, ip, mac) => {
        mac = mac
          .toLowerCase()
          .replaceAll("-", ":")
          .split(":")
          .map((x) => x.padStart(2, "0"))
          .join(":");
        if (
          !/^([a-f0-9]{2}:){5}[a-f0-9]{2}$/.test(mac) ||
          parseInt(mac.slice(0, 2), 16) % 2 ||
          mac === "00:00:00:00:00:00"
        )
          return;
        const key = nic + "|" + ip;
        if (!map.has(key)) map.set(key, { nic, ip, macs: new Set() });
        map.get(key).macs.add(mac);
      };
      const names = {};
      for (const [nic, , ip, , mac] of local || []) {
        let a = ip.split("/")[0];
        if (a.includes(":")) continue;
        names[a] = nic;
        add(nic, a, mac);
      }
      let iface = "—";
      for (let line of text.split("\n")) {
        const win = line.match(/:\s*(\d+\.\d+\.\d+\.\d+)\s+---/);
        if (win) iface = names[win[1]] || win[1];
        const mac = line.match(/\(([\d.]+)\) at ([\da-f:]+) on (\S+)/i);
        const row = line.match(/^\s*([\d.]+)\s+([\da-f-]{17})\s+/i);
        if (mac) add(mac[3], mac[1], mac[2]);
        if (row) add(iface, row[1], row[2]);
      }
      let rows = [...map.values()].sort((a, b) => b.macs.size - a.macs.size);
      arpDest.innerHTML =
        `<p class="note">${new Date().toLocaleTimeString()} · 疑似冲突或映射变化 ${rows.filter((x) => x.macs.size > 1).length} 条</p>` +
        table(
          ["网卡", "IP", "MAC 记录", "判断"],
          rows
            .map((r) =>
              cells([
                r.nic,
                r.ip,
                [...r.macs].join(" / "),
                r.macs.size > 1 ? "疑似冲突" : "单一映射",
              ]),
            )
            .join(""),
        );
    } finally {
      reading = false;
    }
  }
  if (hosts) {
    action("arpRefresh", arp);
    const watch = $("#arpWatch");
    watch.onclick = () => {
      if (timer) {
        clearInterval(timer);
        timer = null;
        watch.textContent = "连续观察";
        return;
      }
      watch.textContent = "停止观察";
      arp();
      timer = setInterval(arp, 5000);
    };
  }
  return () => {
    closed = true;
    clearInterval(timer);
    ctl?.abort();
  };
}
function link(el) {
  el.innerHTML = `<div class="card stack">
 <div class="row op-row">${field("IPv4 或域名", input("linkHost", "127.0.0.1"))}${field("方式", '<select id="linkMode"><option>ICMP</option><option>TCP</option></select>')}${field("端口", input("linkPort", 443, "number"))}${field("间隔（秒）", input("linkInterval", 2, "number"))}${button("linkGo", "开始监控", "primary")}${button("linkStop", "停止")}</div>
 <p class="note">切换页面及收起至托盘后继续监测，保留最近 600 次，超时 1 秒。重新开始或退出后清空。抖动取相邻成功响应的时延差绝对值均值。</p></div>
 <div id="linkData" class="stack"></div>`;
  const host = $("#linkHost"),
    port = $("#linkPort"),
    mode = $("#linkMode"),
    gap = $("#linkInterval"),
    dest = $("#linkData"),
    start = $("#linkGo"),
    stop = $("#linkStop");
  mode.onchange = () => (port.disabled = mode.value === "ICMP");
  let seq = 0,
    timer,
    closed = false;
  async function update(Op = "state") {
    const id = ++seq;
    clearTimeout(timer);
    try {
      const d = await api("/link", {
        Op,
        Host: host.value,
        Interval: +gap.value,
        Port: mode.value === "TCP" ? +port.value : 0,
      });
      if (closed || id !== seq) return;
      if (d.Host) {
        host.value = d.Host;
        gap.value = d.Interval;
        mode.value = d.Port ? "TCP" : "ICMP";
        if (d.Port) port.value = d.Port;
      }
      host.disabled = gap.disabled = mode.disabled = start.disabled = d.Running;
      stop.disabled = !d.Running;
      port.disabled = d.Running || mode.value === "ICMP";
      const rows = d.Rows || [],
        good = rows.filter((r) => r.OK),
        ms = good.map((r) => r.MS);
      const changes = [],
        diff = [];
      rows.forEach((r, i) => {
        const p = rows[i - 1];
        if ((p && p.OK !== r.OK) || (!p && !r.OK))
          changes.push([
            date(r.Time),
            r.IP,
            r.OK ? "恢复" : "首次异常 / 中断",
            r.Status,
          ]);
        if (i && r.OK && p.OK) diff.push(Math.abs(r.MS - p.MS));
      });
      const avg = (a) =>
        a.length
          ? (a.reduce((s, x) => s + x, 0) / a.length).toFixed(2) + " ms"
          : "—";
      const peak = Math.max(...ms, 1),
        last = rows.at(-1);
      dest.innerHTML = `<div class="card stack"><div class="row"><h3 class="grow">${d.Running ? "监测中" : "已停止"} · ${esc(last?.Status || "等待采样")}　${esc(last?.IP)}</h3><small>最近 ${rows.length} 次</small>${button("linkSave", "导出样本")}</div>
 <div class="op-band">${[
   [
     d.Port ? "失败率" : "未响应率",
     rows.length
       ? ((1 - good.length / rows.length) * 100).toFixed(1) + "%"
       : "—",
   ],
   ["平均延迟", avg(ms)],
   ["抖动", avg(diff)],
   ["峰值", ms.length ? Math.max(...ms).toFixed(2) + " ms" : "—"],
 ]
   .map(([k, v]) => `<div><small>${k}</small><strong>${v}</strong></div>`)
   .join("")}</div>
 <div class="op-chart">${rows
   .slice(-100)
   .map(
     (r) =>
       `<i title="${esc(date(r.Time) + " " + r.Status + (r.OK ? " " + r.MS + " ms" : ""))}" style="height:${r.OK ? Math.max(4, (r.MS / peak) * 100) : 100}%;background:${r.OK ? "#139989" : "#e87a62"}"></i>`,
   )
   .join("")}</div>
 <small>最近 100 次 · 绿色为响应时延，橙色为失败。DNS 解析时间未计入时延。</small></div>
 <div class="card stack"><h3>状态变化</h3>${table(["时间", "IP", "变化", "详情"], changes.reverse().map(cells).join(""), "暂无变化")}</div>`;
      $("#linkSave").onclick = () =>
        xlsx(
          [
            ["时间", "目标", "解析 IP", "端口", "状态", "时延 ms"],
            ...rows.map((r) => [
              date(r.Time),
              d.Host,
              r.IP,
              d.Port || "ICMP",
              r.Status,
              r.OK ? r.MS : "",
            ]),
          ],
          "链路监控",
        );
      if (d.Running) timer = setTimeout(() => update(), 1400);
    } catch (e) {
      toast(e.message);
    }
  }
  start.onclick = () => {
    if (mode.value === "TCP" && !(+port.value > 0))
      return toast("请填写有效端口");
    update("start");
  };
  stop.onclick = () => update("stop");
  update();
  return () => {
    closed = true;
    clearTimeout(timer);
  };
}
