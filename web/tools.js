import { speed } from "./meter.js";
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
  busy,
  xlsx,
} from "./lib.js";
import { icon as I } from "./icons.js";
const btn = (id, text, icon, cls = "primary") =>
  `<button class="${cls}" id="${id}">${I(icon)} ${text}</button>`;
const input = (id, value = "", placeholder = "") =>
  `<input id="${id}" placeholder="${esc(placeholder)}" value="${esc(value)}">`;
function ipn(s) {
  const a = s.trim().split(".");
  if (a.length != 4 || a.some((v) => !/^\d{1,3}$/.test(v) || Number(v) > 255))
    throw Error("请检查 IPv4 地址或掩码");
  return a.reduce((x, y) => x * 256 + Number(y), 0);
}
function ip(x) {
  return [24, 16, 8, 0].map((b) => (x >>> b) & 255).join(".");
}
function subnet(el) {
  el.innerHTML = `<div class="card stack"><div class="row" style="align-items:end">${field("IPv4 地址或 CIDR", input("addr", "192.168.1.10"))}${field("原掩码或前缀", input("mask", "255.255.255.0"))}${field("划分为（新前缀）", '<select id="prefix">' + Array.from({ length: 33 }, (_, i) => opt(i, "/" + i)).join("") + "</select>")}${btn("calc", "计算子网", "split")}</div><p class="note">可直接输入 192.168.1.10/24，CIDR 中的前缀优先。/31 按点对点链路计算，/32 表示单一主机。</p></div><div id="netout" class="stack"></div>`;
  $("#prefix").value = "26";
  function calc() {
    const parts = $("#addr").value.split("/"),
      n = ipn(parts[0]),
      s = (parts[1] || $("#mask").value).trim().replace(/^\//, "");
    let bits;
    if (/^\d{1,2}$/.test(s)) bits = +s;
    else {
      const binary = ipn(s).toString(2).padStart(32, "0");
      if (!/^1*0*$/.test(binary)) throw Error("子网掩码必须连续");
      bits = binary.replace(/0/g, "").length;
    }
    if (bits > 32 || parts.length > 2) throw Error("前缀应在 0 到 32 之间");
    const b = +$("#prefix").value;
    if (b < bits) throw Error("新前缀不能小于原前缀");
    const size = 2 ** (32 - bits),
      network = Math.floor(n / size) * size,
      step = 2 ** (32 - b),
      total = size / step,
      skip = b < 31 ? 1 : 0;
    const item = (i) => {
      const a = network + i * step;
      return [
        String(i + 1),
        ip(a) + "/" + b,
        ip(a + skip),
        ip(a + step - 1 - skip),
        skip ? ip(a + step - 1) : "—",
        String(step - 2 * skip),
      ];
    };
    const cols = [
      "序号",
      "子网地址",
      "首个可用地址",
      "末个可用地址",
      "广播地址",
      "可用地址数",
    ];
    $("#netout").innerHTML =
      `<div class="split"><div class="card"><h3>原网络</h3>${kv({ 网络地址: ip(network) + "/" + bits, 子网掩码: ip(2 ** 32 - size), 反掩码: ip(size - 1), 广播地址: bits < 31 ? ip(network + size - 1) : "—" })}</div><div class="card"><h3>划分结果</h3>${kv({ 子网数量: total.toLocaleString(), 新掩码: ip(2 ** 32 - step), 每段可用地址: (step - 2 * skip).toLocaleString(), "当前 IP 所属子网": ip(Math.floor(n / step) * step) + "/" + b })}</div></div><div class="card pad0"><div class="row inset"><h3 class="grow">子网明细</h3><label>从第 <input type="number" id="offset" min="1" max="${total}" value="1" style="width:120px"> 段显示</label>${btn("output", "导出本页", "download", "")}</div><div id="segments"></div></div>`;
    function show() {
      const start = Math.min(
          total - 1,
          Math.max(0, Math.floor(+$("#offset").value) - 1),
        ),
        rows = Array.from({ length: Math.min(total - start, 256) }, (_, i) =>
          item(start + i),
        );
      $("#segments").innerHTML = table(cols, rows.map(cells).join(""));
      $("#output").onclick = () => xlsx([cols, ...rows], "子网明细");
    }
    $("#offset").oninput = show;
    show();
  }
  $("#calc").onclick = busy($("#calc"), calc);
  calc();
}
function network(el) {
  let closed = false,
    seq = 0,
    before = "";
  el.innerHTML = `<div class="card stack"><h3>选择本机网卡</h3><div class="row"><select class="grow" id="service"></select>${btn("lookup", "重新读取", "refresh-cw", "")}</div><pre id="snapshot">读取中…</pre></div><div class="card stack"><h3>更改 IPv4 设置</h3><div class="row">${field("地址配置", '<select id="mode">' + opt("keep", "保持不变") + opt("dhcp", "自动获取 DHCP") + opt("static", "手动配置") + "</select>") + field("DNS", '<select id="dnsMode">' + opt("", "保持不变") + opt("auto", "自动获取") + opt("set", "手动设置") + "</select>")}<div id="dnsVal" hidden>${field("DNS 地址，使用英文逗号分隔", input("dnsInput"))}</div></div><div class="row" id="manual" hidden>${field("IP 地址", input("ip")) + field("子网掩码", input("mask", "255.255.255.0")) + field("默认网关", input("gw"))}</div>
 <div class="banner warn">修改网卡可能中断网络与远程桌面。请在本机操作，先记录原设置。应用前会保存原配置文本，若中断需手动恢复。</div><div>${btn("applyNetwork", "预览配置变更", "settings-2")}</div></div>`;
  $("#mode").onchange = () =>
    ($("#manual").hidden = $("#mode").value != "static");
  $("#dnsMode").onchange = () =>
    ($("#dnsVal").hidden = $("#dnsMode").value != "set");
  async function snapshot() {
    const n = ++seq;
    before = "";
    $("#snapshot").textContent = "正在读取配置…";
    const name = $("#service").value;
    if (!name) return;
    try {
      let v = await api("/network", { Name: name });
      if (!closed && n == seq) {
        before = v;
        $("#snapshot").textContent = v;
      }
    } catch (e) {
      if (!closed && n == seq) $("#snapshot").textContent = e.message;
    }
  }
  api("/network").then((ds) => {
    if (closed) return;
    $("#service").innerHTML = ds.map((s) => opt(s)).join("");
    snapshot();
  });
  $("#lookup").onclick = $("#service").onchange = snapshot;
  $("#applyNetwork").onclick = busy($("#applyNetwork"), async () => {
    const c = {
      Name: $("#service").value,
      Mode: $("#mode").value,
      IP: $("#ip").value.trim(),
      Gateway: $("#gw").value.trim(),
      Mask: $("#mask").value.trim(),
      DNS:
        $("#dnsMode").value == "auto"
          ? "Empty"
          : $("#dnsMode").value == "set"
            ? $("#dnsInput").value.trim()
            : "",
      Before: before,
      Apply: true,
    };
    if (!before || (c.Mode == "keep" && !c.DNS))
      return toast("请先读取配置并选择要修改的项目");
    if (
      !confirm(
        `将修改 ${c.Name}\n地址：${c.Mode == "static" ? [c.IP, c.Mask, c.Gateway].join(" / ") : c.Mode == "dhcp" ? "DHCP" : "保持不变"}\nDNS：${c.DNS == "Empty" ? "自动" : c.DNS || "保持不变"}\n可能立即断网，确认申请系统授权并应用？`,
      )
    )
      return;
    const v = await api("/network", c);
    toast(v.split("\n")[0]);
    if (!closed) snapshot();
  });
  return () => {
    closed = true;
  };
}
export function renderTool(id, el) {
  if (id == "subnet") return subnet(el);
  if (id == "speed") return speed(el);
  if (id == "network") return network(el);
  let closed = false,
    ctl,
    timer,
    stats = {},
    round = 0;
  const dns = id == "dns" || id == "compare",
    http = id == "http" || id == "cert",
    mtr = id == "mtr",
    pub = id == "public";
  el.innerHTML = `<div class="card stack"><div class="row" style="align-items:end">
 ${pub ? "" : field(http ? "网址" : dns ? "域名" : "目标 IP 或域名", input("target", "", http ? "https://example.com" : dns ? "example.com" : "192.168.1.1"))}
 ${dns ? field("记录类型", '<select id="type">' + ["A", "AAAA", "MX", "NS", "TXT", "CNAME"].map((x) => opt(x)).join("") + "</select>") + field("DNS 服务器", input("resolvers", id == "compare" ? "223.5.5.5, 119.29.29.29" : "223.5.5.5")) : ""}
 ${btn("run", pub ? "查询公网 IP" : mtr ? "开始追踪" : "开始检查", pub ? "earth" : "play") + btn("abort", "停止", "square", "")}
 </div><div class="note">${pub ? "查询时会连接 ipwho.is，位置仅供参考。" : dns ? "域名会发送到指定 DNS 服务器。多台以逗号分隔，最多 5 台。" : http ? "检查首次响应，验证 HTTPS 证书，不跟随重定向。" : "逐跳响应受路由设备策略影响，中间节点未回复并不代表端到端丢包。"}</div></div>
 <div class="card stack"><div class="titlebar"><h3>诊断结果</h3><span class="muted small" id="status"></span></div><div id="result" class="stack"><div class="spinner muted">等待检查</div></div></div>`;
  let runningTarget = "";
  el.activity = () =>
    runningTarget
      ? { target: runningTarget, detail: $("#status").textContent }
      : null;
  const stop = () => {
    runningTarget = "";
    ctl?.abort();
    clearTimeout(timer);
    if (!closed) {
      $("#abort").disabled = true;
      $("#run").disabled = false;
      if (mtr) $("#target").disabled = false;
    }
  };
  stop();
  async function execute() {
    ctl = new AbortController();
    const signal = ctl.signal;
    const data = {
      ID: id,
      Target: $("#target")?.value.trim(),
      Resolvers: $("#resolvers")?.value,
      Type: $("#type")?.value,
    };
    if (!pub && !data.Target) {
      stop();
      return toast("请填写目标");
    }
    runningTarget = data.Target || "公网出口";
    $("#run").disabled = true;
    $("#abort").disabled = false;
    if (mtr) $("#target").disabled = true;
    $("#status").textContent = mtr
      ? "第 " + (round + 1) + " 轮进行中"
      : "正在检查…";
    try {
      const res = await api("/tool", data, signal);
      if (closed || signal.aborted) return;
      let html = "";
      if (mtr) {
        round++;
        for (const h of res.Hops) {
          let s = (stats[h.Hop] ??= { ip: "—", ok: 0, miss: 0, sum: 0 });
          s.ip = h.IP || s.ip;
          s.ok += h.OK;
          s.miss += h.Miss;
          s.sum += h.Sum;
        }
        html =
          table(
            ["跳数", "最近地址", "响应次数", "未响应比例", "平均 ms"],
            Object.entries(stats)
              .map(([k, s]) =>
                cells([
                  k,
                  s.ip,
                  s.ok,
                  s.ok + s.miss
                    ? ((100 * s.miss) / (s.ok + s.miss)).toFixed(1) + "%"
                    : "—",
                  s.ok ? (s.sum / s.ok).toFixed(2) : "—",
                ]),
              )
              .join(""),
          ) +
          "<details><summary>本轮原始输出</summary><pre>" +
          esc(res.Raw) +
          "</pre></details>";
        timer = setTimeout(execute, 5000);
      } else if (id == "trace") html = "<pre>" + esc(res.Raw) + "</pre>";
      else if (dns) html = res.map(kv).join("");
      else html = kv(res);
      $("#result").innerHTML = html;
      $("#status").textContent = mtr
        ? `完成 ${round} 轮 · 5 秒后继续`
        : "检查完成";
      if (!mtr) stop();
    } catch (e) {
      if (closed || signal.aborted) return;
      $("#status").textContent = "未完成";
      $("#result").innerHTML =
        '<div class="banner warn">' + esc(e.message) + "</div>";
      stop();
    }
  }
  $("#run").onclick = () => {
    stats = {};
    round = 0;
    execute();
  };
  $("#abort").onclick = () => {
    stop();
    $("#status").textContent = "已停止";
  };
  return () => {
    closed = true;
    stop();
  };
}
