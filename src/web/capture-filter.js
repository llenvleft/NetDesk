import { api, esc } from "./lib.js";
const samples = [
  ["指定主机", "host 192.168.1.10", "只看这台主机的双向流量"],
  ["源地址", "src host 192.168.1.10", "只看从这台主机发出的包"],
  ["目标网段", "dst net 192.168.10.0/24", "仅流向该网段"],
  ["网页访问", "tcp port 80 or tcp port 443", "HTTP 或 HTTPS 的 TCP 流量"],
  ["两台设备", "host 192.168.1.10 and host 192.168.1.20", "两端之间的双向流量"],
  [
    "业务端口",
    "host 192.168.1.10 and tcp port 8443",
    "同时满足主机、协议和端口条件",
  ],
  ["DNS", "udp port 53 or tcp port 53", "传统 DNS 请求与响应"],
  ["Ping", "icmp or icmp6", "IPv4 和 IPv6 的 ICMP 报文"],
  ["地址解析", "arp", "查看以太网 ARP 请求与应答"],
  ["排除端口", "tcp and not port 22", "排除 SSH 默认端口"],
  ["端口范围", "udp dst portrange 5000-5010", "目标端口在范围内的 UDP 报文"],
  [
    "组合条件",
    "net 10.0.0.0/8 and (tcp port 443 or udp port 443)",
    "网段条件与一组端口条件同时生效",
  ],
];
export function captureFilter(el) {
  el.innerHTML = `<div class="row">
 <label for="captureBpf"><b>抓包条件</b> · BPF</label>
 <input id="captureBpf" maxlength="1024" placeholder="例如 host 192.168.1.10 and tcp port 443" autocomplete="off" spellcheck="false">
 <button class="dg-validate">检查语法</button><button class="dg-guide" aria-expanded="false">抓包语法教程</button></div>
 <div class="row dg-quick"><span>常用</span>${[
   ["全部", ""],
   ["TCP", "tcp"],
   ["UDP", "udp"],
   ["DNS", samples[6][1]],
   ["Ping", samples[7][1]],
   ["ARP", "arp"],
   ["HTTPS", "tcp port 443 or udp port 443"],
 ]
   .map(
     ([label, value]) => `<button data-bpf="${esc(value)}">${label}</button>`,
   )
   .join("")}<button class="dg-build" type="button">按条件生成</button></div>
 <dialog class="dg-builder" aria-label="生成抓包条件">
  <form class="stack">
    <h3>生成抓包条件</h3>
    <label class="field">方向<select name="Direction"><option value="">双向</option><option value="src ">仅来源</option><option value="dst ">仅目的</option></select></label>
    <label class="field">主机 IP 或网段（可选）<input name="Address" placeholder="192.168.1.10 或 192.168.1.0/24" autocomplete="off" maxlength="55"></label>
    <div class="row"><label class="field grow">协议<select name="Protocol"><option value="">不限</option><option value="tcp">TCP</option><option value="udp">UDP</option></select></label>
    <label class="field grow">端口（可选）<input name="Port" type="number" min="1" max="65535" placeholder="1–65535"></label></div>
    <small>方向同时作用于地址和端口。双向可匹配请求及回包。填入后可继续编辑表达式。</small>
    <output class="dg-error" role="alert"></output>
    <div class="row"><span class="grow"></span><button type="button" class="dg-cancel">取消</button><button class="primary">填入条件</button></div>
  </form>
 </dialog>
 <small class="dg-valid" role="status"></small>
 <div class="dg-tutorial" hidden>
 <b>先填条件，再开始抓包</b>
 <p>使用 tcpdump / libpcap 的 BPF 写法。留空抓取全部可见流量。条件在采集前生效，未匹配的包不会进入问诊或导出。已开始时需先停止才能修改。下方表格的筛选只改变显示，不会改变原始缓存。</p>
 <p><code>src</code> 表示来源，<code>dst</code> 表示目的，不写方向就匹配双向。<code>and</code> 要求同时满足，<code>or</code> 表示任选其一，<code>not</code> 用来排除。混用时请用括号分组。</p>
 <p>例如 Wireshark 的显示过滤式 <code>ip.addr == 192.168.1.10</code> 在这里要写成 <code>host 192.168.1.10</code>。点示例可填入条件，再替换为实际 IP 或端口。</p>
 <div class="dg-examples">${samples.map(([label, value, help]) => `<button data-bpf="${esc(value)}"><b>${label}</b> · ${help}<code>${esc(value)}</code></button>`).join("")}</div></div>`;
  const $ = (s) => el.querySelector(s),
    input = $("#captureBpf"),
    check = $(".dg-validate"),
    guide = $(".dg-guide"),
    tutorial = $(".dg-tutorial"),
    note = $(".dg-valid");
  let seq = 0,
    locked = false,
    checking = false;
  function show(text, error = false) {
    note.textContent = text;
    note.classList.toggle("dg-error", error);
  }
  function edit() {
    seq++;
    checking = false;
    check.disabled = locked;
    show(
      input.value.trim()
        ? "仅用于下一次实时抓包。"
        : "条件留空 · 抓取全部可见流量，自动排除本程序的本地通信。",
    );
  }
  edit();
  input.oninput = edit;
  const builder = $(".dg-builder");
  const form = builder.querySelector("form");
  form.oninput = () => {
    form.querySelector("output").textContent = "";
  };
  $(".dg-build").onclick = () => {
    form.oninput();
    builder.showModal();
  };
  $(".dg-cancel").onclick = () => builder.close();
  form.onsubmit = (e) => {
    e.preventDefault();
    if (locked) return;
    const { Direction, Protocol, Address, Port } = form.elements;
    const address = Address.value.trim();
    const dir = Direction.value;
    const terms = [];
    const problem = (text) => (form.querySelector("output").textContent = text);
    if (address) {
      const [ip, bits, ...extra] = address.split("/");
      const ipv6 = ip.includes(":");
      let valid =
        /^(?:0|[1-9]\d{0,2})(?:\.(?:0|[1-9]\d{0,2})){3}$/.test(ip) &&
        ip.split(".").every((x) => +x < 256);
      if (ipv6 && /^[0-9a-f:.]+$/i.test(ip)) {
        try {
          new URL("http://[" + ip + "]/");
          valid = true;
        } catch {
          valid = false;
        }
      }
      if (
        !valid ||
        extra.length ||
        (bits !== undefined &&
          (!/^(0|[1-9]\d{0,2})$/.test(bits) || +bits > (ipv6 ? 128 : 32)))
      )
        return problem("请输入有效的 IPv4、IPv6 地址或 CIDR 网段。");
      terms.push(dir + (bits === undefined ? "host " : "net ") + address);
    }
    if (Protocol.value) terms.push(Protocol.value);
    if (Port.value) terms.push(dir + "port " + Number(Port.value));
    if (!terms.length) return problem("请至少指定一项条件。");
    input.value = terms.join(" and ");
    builder.close();
    edit();
    check.click();
  };
  guide.onclick = () => {
    tutorial.hidden = !tutorial.hidden;
    guide.setAttribute("aria-expanded", String(!tutorial.hidden));
    guide.textContent = tutorial.hidden ? "抓包语法教程" : "收起教程";
  };
  el.onclick = (e) => {
    const b = e.target.closest("[data-bpf]");
    if (!b || locked) return;
    input.value = b.dataset.bpf;
    edit();
    input.focus();
  };
  check.onclick = async () => {
    const n = ++seq,
      filter = input.value.trim();
    if (!filter) return edit();
    checking = true;
    check.disabled = true;
    show("正在编译条件…");
    try {
      await api("/diag/filter", { filter });
      if (n === seq)
        show("语法检查通过 · 按以太网预检，启动时会在所选网卡再次校验。");
    } catch (e) {
      if (n === seq) show(e.message, true);
    } finally {
      if (n === seq) {
        checking = false;
        check.disabled = locked;
      }
    }
  };
  return {
    value: () => input.value.trim(),
    error: (text) => show(text, true),
    sync(running, busy, value) {
      if (busy && !locked) {
        seq++;
        checking = false;
      }
      locked = running || busy;
      input.disabled = locked;
      $(".dg-build").disabled = locked;
      if (locked && builder.open) builder.close();
      check.disabled = locked || checking;
      for (const b of el.querySelectorAll("[data-bpf]")) b.disabled = locked;
      if (running) {
        seq++;
        checking = false;
        input.value = value || "";
        show("当前采集条件 · " + (value || "全部可见流量") + "　停止后可修改");
      } else if (!busy && note.textContent.startsWith("当前采集条件")) edit();
    },
  };
}
