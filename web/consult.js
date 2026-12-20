import { providers, interpret } from "./providers.js";
import { api, esc, save, toast, opt } from "./lib.js";
import { icon as I } from "./icons.js";

const questions = [
  "为什么会丢包？",
  "哪些 TCP 连接没有建立？",
  "谁发起了复位？",
  "DNS 解析有问题吗？",
  "为什么响应慢？",
];
const stamp = (p) =>
  new Date(p.Time).toTimeString().slice(0, 8) +
  "." +
  String(p.Micros % 1000000).padStart(6, "0");
const ep = (ip, port) =>
  !port ? ip : (ip.includes(":") ? "[" + ip + "]" : ip) + ":" + port;
const route = (p) => ep(p.Src, p.SP) + " → " + ep(p.Dst, p.DP);
const info = (p) =>
  [
    p.Proto,
    p.Info,
    p.Proto === "TCP"
      ? `SEQ ${p.Seq}   ACK ${p.Ack}   窗口 ${p.Window}   数据 ${p.DataLen} B`
      : "",
    `保存 ${p.Saved}/${p.Length} B`,
  ]
    .filter(Boolean)
    .join(" · ");

export function consult(root, locate) {
  root.innerHTML = `<div class="qaTitle"><span class="qaIcon">${I("scan-search", 21)}</span><h3>抓包问诊</h3><small class="qaCoverage"></small>
 <button class="text qaSettings">${I("settings-2", 16)} API 设置</button>
 <button class="text qaExport" hidden>${I("download", 15)} 保存问诊</button>
 <button class="text qaReset" hidden>${I("refresh-cw", 15)} 新问题</button></div>
 <details class="qaPast" hidden><summary></summary><div></div></details>
 <div class="qaLatest"></div>
 <div class="qaPrompts">${questions.map((q) => `<button type="button">${q}</button>`).join("")}</div>
 <div class="qaCompose">
 <textarea aria-label="故障描述" maxlength="1000" rows="2" placeholder="描述故障和抓包位置，例如：网闸外端 56443 端口偶尔连不上，卡在哪一步？"></textarea>
 <div class="qaActions"><select aria-label="问诊方式" class="qaMode">${opt("offline", "离线分析") + opt("ollama", "本机 Ollama")}</select><select aria-label="本机模型" hidden class="qaModel"></select><button class="text qaRefresh" hidden title="刷新本机模型" aria-label="刷新本机模型">${I("refresh-cw", 16)}</button>
 <small class="qaHint"></small><button class="primary qaSend">${I("activity")} 开始问诊</button></div>
 </div>
 <div class="qaPrivacy" hidden>仅向 127.0.0.1:11434 提交最近 10 轮问题、统计与代表包头，含 IP 和端口。请使用可信的本地模型，解读需要对照包号复核。</div>
 <div class="qaMessage" role="status"></div>`;
  const $ = (s) => root.querySelector(s);
  const input = $("textarea"),
    submit = $(".qaSend"),
    mode = $(".qaMode"),
    model = $(".qaModel"),
    message = $(".qaMessage");
  const services = providers(mode, $(".qaSettings"), message);
  const localHint = $(".qaPrivacy").textContent;
  let session = [],
    revision,
    ready = false,
    job,
    loading,
    cache = [],
    closed = false,
    active = false;
  function controls() {
    submit.disabled = !job && (!ready || !input.value.trim());
    input.disabled = !ready || !!job;
    $(".qaHint").textContent = job
      ? "正在分析…"
      : !ready
        ? active
          ? "请先停止抓包"
          : "请先导入或采集数据"
        : session.length
          ? "沿用上文，最多 10 轮"
          : "仅分析包头 · 不读取业务正文";
    mode.disabled = !!job;
    $(".qaSettings").disabled = !!job;
    model.disabled = !!job || !!loading;
    $(".qaRefresh").disabled = !!job || !!loading;
    $(".qaReset").hidden = $(".qaExport").hidden = !session.length;
    $(".qaExport").disabled = !!job;
    submit.innerHTML = job
      ? I("square", 14) + " 停止"
      : I("activity") + (session.length ? " 继续追问" : " 开始问诊");
  }
  function reset() {
    job?.abort();
    job = null;
    session = [];
    input.value = "";
    $(".qaPast").hidden = true;
    $(".qaPast").open = false;
    $(".qaPast div").replaceChildren();
    $(".qaLatest").replaceChildren();
    message.textContent = "";
    controls();
  }
  function draw() {
    const past = $(".qaPast");
    past.hidden = session.length < 2;
    $("summary").textContent = "前面的 " + (session.length - 1) + " 轮问诊";
    $(".qaPast div").innerHTML = session
      .slice(0, -1)
      .map(
        (x, i) =>
          `<details><summary>${esc(x.q)}</summary>${report(x, i)}</details>`,
      )
      .join("");
    past.open = false;
    const last = session.at(-1);
    $(".qaLatest").innerHTML =
      `<div class="qaQuestion">${esc(last.q)}</div>${report(last, session.length - 1)}`;
    controls();
  }
  function report(x, i) {
    const a = x.result;
    const rows = a.Findings.map(
      (
        r,
        j,
      ) => `<details class="qaFinding ${r.Level}" ${j === 0 ? "open" : ""}><summary>${esc(r.Title)}</summary>
 <p>${esc(r.Fact)}</p>
 <div class="qaEvidence">${(r.Evidence || []).map((p) => `<button data-turn="${i}" data-pid="${p.ID}" title="${esc(route(p) + " · " + p.Info)}">#${p.ID} <span>${esc(stamp(p))}</span></button>`).join("")}</div>
 <div class="qaPacket" hidden></div>
 <div class="qaNext"><strong>下一步</strong> ${esc(r.Next)}</div></details>`,
    ).join("");
    return `<div class="qaRange">${esc(a.Scope)}　·　匹配 ${a.Matched.toLocaleString()} / ${a.Analyzed.toLocaleString()} 包</div>
 ${rows || "<b>" + esc(a.Summary) + "</b>"}
 ${
   a.Missing
     ? `<details class="qaFlows"><summary>查看未完成握手的 ${a.Missing} 次尝试${a.Missing > 100 ? "（显示前 100 次）" : ""}</summary>
 <div class="tablewrap"><table><thead><tr><th>首包</th><th>发起时间</th><th>连接方向</th><th>SYN 数</th><th>观察结果</th></tr></thead><tbody>${a.Incomplete.map(({ First: p, Count, Reason }) => `<tr><td><button class="text" data-focus="${p.ID}" title="追问该连接">#${p.ID}</button></td><td>${esc(stamp(p))}</td><td>${esc(route(p))}</td><td>${Count}</td><td>${esc(Reason)}</td></tr>`).join("")}</tbody></table></div></details>`
     : ""
 }
 <p class="qaLimit">${esc(a.Limit)}</p>
 ${x.ai ? `<section class="qaInterpret"><b>${esc(x.model)}</b><p>${esc(x.ai)}</p>${x.aliases?.length ? `<details><summary>主机编号对照</summary>${esc(x.aliases.join("　"))}</details>` : ""}</section>` : ""}`;
  }
  function setPrompt(s) {
    if (job) return;
    input.value = s;
    controls();
    if (ready) input.focus();
  }
  root.onclick = (e) => {
    const btn = e.target.closest("button");
    if (!btn) return;
    if (btn.closest(".qaPrompts")) setPrompt(btn.textContent);
    if (btn.dataset.pid) {
      const p = session[+btn.dataset.turn]?.result.Findings.flatMap(
        (f) => f.Evidence || [],
      ).find((x) => x.ID === +btn.dataset.pid);
      if (!p) return;
      const box = btn.closest(".qaFinding").querySelector(".qaPacket");
      box.hidden = false;
      box.innerHTML = `<b>#${p.ID}　${esc(stamp(p))}　${esc(route(p))}</b><br>${esc(info(p))}<br><button class="text" data-focus="${p.ID}">追问这条流</button> ${cache.some((x) => x.ID === p.ID) ? `<button class="text" data-locate="${p.ID}">在表格定位</button>` : "仅保留包头"}`;
    }
    if (btn.dataset.focus)
      setPrompt("请分析 #" + btn.dataset.focus + " 所在的连接");
    if (btn.dataset.locate) locate(+btn.dataset.locate);
  };
  async function models() {
    loading?.abort();
    const ctl = (loading = new AbortController());
    model.innerHTML = opt("", "读取本机模型…");
    message.textContent = "";
    controls();
    try {
      const options = await api("/diag/models", {}, ctl.signal);
      if (!ctl.signal.aborted)
        model.innerHTML = options.map((x) => opt(x)).join("");
    } catch (e) {
      if (!ctl.signal.aborted) {
        model.innerHTML = opt("", "暂不可用");
        message.textContent = e.message;
      }
    } finally {
      if (loading === ctl) {
        loading = null;
        controls();
      }
    }
  }
  mode.onchange = () => {
    const off = mode.value === "offline";
    const native = mode.value === "ollama";
    model.hidden = $(".qaRefresh").hidden = !native;
    $(".qaPrivacy").hidden = off;
    const p = services.current();
    $(".qaPrivacy").textContent = p
      ? p.Base +
        (services.hasKey()
          ? ""
          : " · 未设置密钥，如需鉴权请在 API 设置中填写") +
        " · 识别到的 IP 将替换为主机编号。确认预览后才发送，模型解读请对照包号复核。"
      : localHint;
    message.textContent = "";
    if (!native) loading?.abort();
    else models();
  };
  $(".qaRefresh").onclick = models;
  $(".qaReset").onclick = () => {
    reset();
    input.focus();
  };
  input.oninput = controls;
  input.onkeydown = (e) => {
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing && !job) {
      e.preventDefault();
      if (!submit.disabled) submit.click();
    }
  };
  submit.onclick = async () => {
    if (job) {
      job.abort();
      return;
    }
    const q = input.value.trim();
    if (!q || !ready) return;
    const ctl = (job = new AbortController());
    const request = {
      Revision: revision,
      Turns: [...session.map((x) => x.q), q].slice(-10),
    };
    message.textContent = "";
    controls();
    let entry;
    try {
      const result = await api("/diag/ask", request, ctl.signal);
      if (closed || ctl.signal.aborted) return;
      entry = { q, result };
      session = [...session, entry].slice(-10);
      input.value = "";
      draw();
      $(".qaLatest").scrollIntoView({ block: "nearest" });
      if (mode.value === "ollama" && result.Matched) {
        if (!model.value || loading) {
          message.textContent = "本机模型不可用，已显示离线分析。";
          return;
        }
        entry.model = "本机模型解读 · " + model.value;
        message.textContent = "正在用本机模型解读，可先核对上方证据…";
        const reply = await api(
          "/diag/explain",
          { ...request, Model: model.value },
          ctl.signal,
        );
        if (closed || ctl.signal.aborted) return;
        entry.ai = reply.text;
        message.textContent = "";
        draw();
      } else if (services.current() && result.Matched) {
        const p = services.current();
        entry.model = "模型解读 · " + p.Name + " / " + p.Model;
        message.textContent = "正在准备预览或等待模型回复，可停止解读…";
        const reply = await interpret({ ...request, Model: p.ID }, ctl.signal);
        if (closed || ctl.signal.aborted) return;
        if (!reply) {
          message.textContent = "未发送，已保留离线结果。";
          return;
        }
        entry.ai = reply.text;
        entry.aliases = reply.aliases;
        message.textContent = "";
        draw();
      }
    } catch (e) {
      if (job === ctl && !closed)
        message.textContent = ctl.signal.aborted
          ? entry
            ? "已停止模型解读，离线结果已保留。"
            : "已停止问诊。"
          : e.message;
    } finally {
      if (job === ctl) {
        job = null;
        controls();
      }
    }
  };
  $(".qaExport").onclick = async () => {
    const lines = ["NetDesk 抓包问诊", "含网络地址与端口，请妥善保管。"];
    for (const x of session) {
      const a = x.result;
      lines.push(
        "",
        x.q,
        a.Scope +
          " · 匹配 " +
          a.Matched +
          " / 分析 " +
          a.Analyzed +
          " / 共 " +
          a.Total +
          " 包",
        a.Summary,
      );
      for (const f of a.Findings) {
        lines.push(
          f.Title,
          f.Fact,
          ...(f.Evidence || []).map(
            (p) =>
              "#" +
              p.ID +
              "  " +
              new Date(p.Time).toLocaleDateString() +
              " " +
              stamp(p) +
              "  " +
              route(p) +
              "  " +
              info(p),
          ),
          "下一步　" + f.Next,
        );
      }
      if (a.Missing) {
        lines.push(
          "未完成握手的尝试（前 " +
            a.Incomplete.length +
            " / " +
            a.Missing +
            "）",
        );
        for (const { First: p, Count, Reason } of a.Incomplete)
          lines.push(
            "#" +
              p.ID +
              " " +
              stamp(p) +
              " " +
              route(p) +
              " SYN × " +
              Count +
              " " +
              Reason,
          );
      }
      lines.push(a.Limit);
      if (x.ai) lines.push(x.model, x.ai, ...(x.aliases || []));
    }
    try {
      await save(
        new Blob(["\ufeff" + lines.join("\r\n")], { type: "text/plain" }),
        "NetDesk-抓包问诊.txt",
      );
    } catch (e) {
      toast(e.message);
    }
  };
  controls();
  return {
    sync(s, busy) {
      ready = !s.running && !!s.total && !busy;
      active = s.running;
      cache = s.rows;
      if (revision !== s.revision) {
        revision = s.revision;
        reset();
      }
      $(".qaCoverage").textContent = s.total
        ? `${s.headers < s.total ? "最近 " : ""}${s.headers.toLocaleString()} 个包头`
        : "";
      controls();
    },
    close() {
      closed = true;
      services.close();
      loading?.abort();
      job?.abort();
    },
  };
}
