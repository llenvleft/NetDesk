import { $, post, speedController } from "./lib.js";
import { icon as I } from "./icons.js";
import { setupPicker, nodeTitle } from "./node-picker.js";

const labels = [0, 5, 10, 25, 50, 100, 200, 500, 1000, 2500, 5000];
function fraction(speed) {
  const i = labels.findIndex((n) => n > speed);
  if (i < 0) return 1;
  if (i === 0) return 0;
  return (
    (i - 1 + (speed - labels[i - 1]) / (labels[i] - labels[i - 1])) /
    (labels.length - 1)
  );
}
function dial() {
  let lines = "";
  const xy = (t, r) => [180 + r * Math.cos(t), 180 + r * Math.sin(t)];
  for (let i = 0; i <= 100; i++) {
    const a = ((135 + 2.7 * i) * Math.PI) / 180,
      main = i % 10 === 0;
    const [x, y] = xy(a, 149),
      [x2, y2] = xy(a, main ? 133 : 142);
    lines += `<line x1="${x}" y1="${y}" x2="${x2}" y2="${y2}" stroke="${main ? "#aac2d7" : "#47526c"}" stroke-width="${main ? 2.3 : 1.4}"/>`;
    if (main) {
      const [x, y] = xy(a, 115);
      lines += `<text x="${x}" y="${y + 4}" text-anchor="middle" font-size="12" fill="#b1bed4">${labels[i / 10]}</text>`;
    }
  }
  return `<svg viewBox="0 0 360 330" aria-label="实时速率仪表，刻度单位 Mbps">
 <defs><linearGradient id="turquoise"><stop stop-color="#4593ff"/><stop offset="1" stop-color="#50f4cc"/></linearGradient><linearGradient id="violet"><stop stop-color="#7f87ff"/><stop offset="1" stop-color="#e3a1ff"/></linearGradient></defs>
 <g fill="none" transform="rotate(135 180 180)" stroke-width="8" stroke-linecap="round">
 <circle cx="180" cy="180" r="161" stroke="#38435a" stroke-dasharray="758.69 1012"/>
 <circle cx="180" cy="180" r="161" stroke="url(#turquoise)" id="litArc" stroke-dasharray="0 1012"/>
 <g id="dialTip"><circle cx="341" cy="180" r="7" fill="white" stroke="#34c5c1" stroke-width="3"/></g></g>${lines}</svg>`;
}
const metric = (k, label, icon) =>
  `<div class="speedStat" id="stat${k}"><div>${I(icon, 17)} ${label} <small>${k === "Up" || k === "Down" ? '<span class="rateUnit">Mbps</span>' : "ms"}</small></div><b id="meter${k}">—</b></div>`;
const trace = (k) =>
  `<svg id="trace${k}" viewBox="0 0 230 95" preserveAspectRatio="none" aria-hidden="true"><defs><linearGradient id="area${k}" x1="0" y1="0" x2="0" y2="1"><stop stop-color="currentColor" stop-opacity=".28"/><stop offset="1" stop-color="currentColor" stop-opacity="0"/></linearGradient></defs><path d="M0 25 H230 M0 55 H230 M0 85 H230" stroke="#ffffff18" stroke-dasharray="3 5"/><path fill="url(#area${k})"/><polyline stroke="currentColor" fill="none" stroke-linejoin="round" stroke-width="2"/></svg>`;
export function speed(el) {
  el.innerHTML = `<section class="speedScreen">
 <div class="speedTop"><div><i></i><span id="selectedMode">智能选点</span></div><button id="meterHistory">${I("history")} 测速历史</button><button id="unit" title="切换 Mbps 和 MB/s">${I("settings-2")} Mbps</button></div>
 <div class="speedStats">${metric("Down", "下载", "arrow-down-to-line")}${metric("Up", "上传", "arrow-up-from-line")}${metric("RTT", "延迟", "timer")}${metric("Jitter", "抖动", "activity")}</div>
 <div class="speedCenter">
 ${trace("Down")}
 <div class="speedDial">${dial()}
 <button id="liveBegin" disabled>开始测速</button>
 <div class="speedNumber" hidden><div id="phase"></div><b id="nowRate"></b><span class="rateUnit">Mbps</span></div>
 <button id="runAction" hidden></button></div>
 ${trace("Up")}
 </div>
 <div id="meterStatus" role="status"></div>
 <div class="speedPair"><div>${I("monitor", 24)}<div><small id="exitLabel">公网 IP</small><b id="meterIP" dir="ltr"></b><small id="meterExit"></small></div></div>
 <div class="connector"><span></span>${I("earth", 21)}<span></span></div>
 <div>${I("server", 24)}<div><b id="meterNode"></b><small id="meterHost"></small></div></div>
 <button id="changeNode" disabled>更换测速节点 ${I("chevron-right", 16)}</button></div>
 <div id="liveFill"></div></section>
 <div class="row speedFoot"><small class="grow" id="privacy"></small><button id="customOpen" disabled>${I("plus")} 自定义节点</button><button id="lanOpen" disabled>内网互测</button></div>`;
  const begin = $("#liveBegin"),
    action = $("#runAction"),
    status = $("#meterStatus");
  const controls = [
    "#changeNode",
    "#customOpen",
    "#lanOpen",
    "#meterHistory",
  ].map($);
  let closed = false,
    task,
    choice,
    paths = {},
    reading,
    unit = 1;
  el.activity = () =>
    task
      ? {
          target: reading?.Node || choice?.Name || "自动选点",
          detail: reading?.Stage || "连接节点",
        }
      : null;
  const val = (sel, text) => ($(sel).textContent = text);
  function graph(key, d, active) {
    const svg = $("#trace" + key),
      list = paths[key];
    if (active && d[key] > 0 && list[list.length - 1] !== d[key])
      list.push(d[key]);
    const max = Math.max(1, ...list);
    const points = list
      .map((v, i) =>
        [((i + 1) * 230) / list.length, 85 - (v * 78) / max].join(","),
      )
      .join(" ");
    svg
      .querySelector("polyline")
      .setAttribute("points", list.length ? "0,85 " + points : "");
    svg
      .querySelector("path[fill]")
      .setAttribute("d", list.length ? "M0,85 L" + points + " L230,85 Z" : "");
  }
  function paint(d) {
    reading = d;
    const up = d.Stage === "上传测速",
      done = d.Stage === "测速完成",
      failure = d.Stage === "未完成" || d.Stage === "已停止";
    if (paths.host !== d.Host || failure || !d.Stage)
      paths = { Down: [], Up: [], host: d.Host };
    const rate = up ? d.Up : d.Down;
    const target = fraction(rate || 0);
    $("#litArc").setAttribute("stroke-dasharray", target * 758.69 + " 1012");
    $("#litArc").setAttribute(
      "stroke",
      up ? "url(#violet)" : "url(#turquoise)",
    );
    $("#dialTip").setAttribute(
      "transform",
      "rotate(" + target * 270 + " 180 180)",
    );
    $("#dialTip circle").setAttribute("stroke", up ? "#c592ff" : "#39cec7");
    val("#phase", done ? "下载速度" : d.Stage || "");
    val("#nowRate", rate > 0 ? (rate / unit).toFixed(2) : "—");
    for (const k of ["Down", "Up"]) {
      val("#meter" + k, d[k] > 0 ? (d[k] / unit).toFixed(2) : "—");
      graph(k, d, d.Stage === (k === "Down" ? "下载测速" : "上传测速") || done);
    }
    for (const k of ["RTT", "Jitter"])
      val("#meter" + k, d.RTT ? d[k].toFixed(2) : "—");
    val("#meterNode", d.Node || nodeTitle(choice) || "智能选择");
    val(
      "#meterHost",
      d.Host ||
        choice.Base?.replace(/^https?:\/\//, "") ||
        (d.Stage === "智能选点"
          ? "正在检测可用节点"
          : "优先同运营商、低延迟节点"),
    );
    val(
      "#meterExit",
      [d.Exit?.Region, d.Exit?.Provider].filter(Boolean).join(" · ") ||
        (choice.Custom || choice.ID === "lan"
          ? "本机直连"
          : d.Stage && !failure
            ? "正在识别运营商…"
            : "当前网络"),
    );
    const local = choice.ID === "lan",
      nodeIP = d.NodeIP,
      address = nodeIP || d.Exit?.IP;
    const ref = d.Exit?.IPSource === "IPIP" ? "IP" : d.Exit?.IPSource;
    const different = nodeIP && d.Exit?.IP && nodeIP !== d.Exit.IP;
    if (different) val("#meterExit", "与查询出口不同");
    val(
      "#exitLabel",
      local
        ? "当前网络"
        : nodeIP
          ? "公网 IP · 节点返回"
          : ref
            ? "公网 IP · " + ref + " 参考"
            : "公网 IP",
    );
    $("#meterIP").hidden = local;
    val(
      "#meterIP",
      address ||
        (!d.Stage || d.Stage === "已停止"
          ? "开始后识别"
          : failure ||
              done ||
              (d.Exit?.Provider &&
                d.Stage !== "连接节点" &&
                d.Stage !== "智能选点")
            ? "未获取"
            : "正在识别…"),
    );
    $("#meterIP").title = nodeIP
      ? "由本次测速节点返回"
      : address
        ? "查询服务观察到的公网出口。代理或分流可能使测速地址不同。"
        : "";
    $("#meterExit").title = different
      ? "测速节点与出口查询看到的地址不同，可能存在代理或分流。"
      : [d.Exit?.Source?.replaceAll("IPIP", "IP"), d.Exit?.Note]
          .filter(Boolean)
          .join(" · ");
    status.classList.toggle("failed", failure);
    status.textContent = done
      ? d.Note || "测速完成，结果已保存至本机"
      : d.Note || d.Stage || "";
    $("#liveFill").style.width =
      (done
        ? 100
        : !d.Stage || failure
          ? 0
          : up
            ? 55 + d.Progress * 45
            : d.Stage === "下载测速"
              ? 10 + d.Progress * 45
              : d.Stage === "测量延迟"
                ? 7
                : 2) + "%";
    begin.hidden = !!d.Stage && !failure;
    action.hidden = !begin.hidden;
    $(".speedNumber").hidden = !begin.hidden;
    $(".speedDial").classList.toggle("running", begin.hidden);
    action.textContent = done ? "重新测速" : "停止测速";
    begin.textContent = failure ? "重新测速" : "开始测速";
  }
  const picker = setupPicker(el, (n) => {
    choice = n;
    val(
      "#selectedMode",
      n.ID === "auto"
        ? "智能选点"
        : n.Custom
          ? "自定义节点"
          : n.ID === "lan"
            ? "内网互测"
            : "手动选点",
    );
    val(
      "#privacy",
      n.ID === "lan"
        ? "仅与配对设备传输测试数据。"
        : n.Custom
          ? "仅连接选定的测速服务，每次最多传输 64 MiB。"
          : "公网测速可能消耗较多流量。服务方可记录 IP 和结果。",
    );
    begin.disabled = false;
    for (const b of controls) b.disabled = false;
    paint({});
  });
  $("#unit").onclick = () => {
    if (!choice) return;
    unit = unit === 1 ? 8 : 1;
    const name = unit === 1 ? "Mbps" : "MB/s";
    $("#unit").innerHTML = I("settings-2") + " " + name;
    for (const v of el.querySelectorAll(".rateUnit")) v.textContent = name;
    $(".speedDial>svg").setAttribute(
      "aria-label",
      "实时速率仪表，刻度单位 " + name,
    );
    el.querySelectorAll(".speedDial text").forEach(
      (v, i) => (v.textContent = labels[i] / unit),
    );
    paint(reading);
  };
  begin.onclick = action.onclick = async () => {
    if (task) {
      task.abort();
      return;
    }
    task = speedController();
    for (const b of controls) b.disabled = true;
    paths = { Down: [], Up: [] };
    paint({ Stage: choice.ID === "auto" ? "智能选点" : "连接节点" });
    try {
      const { ID, IP, Key, Size } = choice;
      const response = await post(
        "/live-speed",
        { ID, IP, Key, Size },
        task.signal,
      );
      const reader = response.body.getReader(),
        decoder = new TextDecoder();
      let buffer = "",
        ended = false;
      while (!closed && !task.signal.aborted) {
        const part = await reader.read();
        if (closed) return;
        if (part.done) break;
        buffer += decoder.decode(part.value, { stream: true });
        const lines = buffer.split("\n");
        buffer = lines.pop();
        for (const line of lines) {
          if (!line) continue;
          const d = JSON.parse(line);
          if (d.Delays) picker.measured(d.Delays);
          if (d.Stage === "测速完成" || d.Stage === "未完成")
            picker.finished(d.NodeID, d.Stage === "测速完成", d.RTT);
          paint(d);
          ended = d.Stage === "测速完成" || d.Stage === "未完成";
        }
      }
      if (!ended) throw Error("测速连接中断，请重试");
    } catch (e) {
      if (!closed)
        paint(
          task.signal.aborted
            ? { Stage: "已停止", Note: "已停止，本次结果未保存" }
            : { Stage: "未完成", Note: e.message },
        );
    } finally {
      task = null;
      if (!closed) for (const b of controls) b.disabled = false;
    }
  };
  $("#meterHistory").onclick = () => {
    $('aside [data-go="history"]').click();
    $("#tab").value = "speed";
    $("#tab").dispatchEvent(new Event("change"));
  };
  return () => {
    closed = true;
    task?.abort();
    picker.close();
  };
}
