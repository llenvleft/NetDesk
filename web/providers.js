import { api, opt, esc } from "./lib.js";
import { icon as I } from "./icons.js";
const presets = [
  ["自定义服务", ""],
  ["LM Studio", "http://127.0.0.1:1234/v1"],
  ["vLLM", "http://127.0.0.1:8000/v1"],
  ["llama.cpp", "http://127.0.0.1:8080/v1"],
  ["Ollama 兼容模式", "http://127.0.0.1:11434/v1"],
  ["DeepSeek", "https://api.deepseek.com/v1"],
  ["通义千问 · 北京", "https://dashscope.aliyuncs.com/compatible-mode/v1"],
  ["硅基流动", "https://api.siliconflow.cn/v1"],
  ["OpenAI", "https://api.openai.com/v1"],
  ["Gemini", "https://generativelanguage.googleapis.com/v1beta/openai"],
  ["Anthropic", "https://api.anthropic.com/v1", "anthropic"],
];
const endpoint = "/diag/providers";
const modal = (title, html) => {
  const d = document.createElement("dialog");
  d.className = "qaDialog";
  d.innerHTML = `<div class="row between"><h2>${title}</h2><button class="text qClose" aria-label="关闭">${I("x", 20)}</button></div>${html}`;
  document.body.append(d);
  d.querySelector(".qClose").onclick = () => d.close();
  d.addEventListener("close", () => d.remove(), { once: true });
  return d;
};
const plainWarning = (url) =>
  url.startsWith("http://") &&
  !/^http:\/\/(127\.[0-9.]+|localhost|\[::1\])(:|\/|$)/i.test(url);
export function providers(mode, button, notice) {
  let state = { items: [], hasKey: {} },
    dialog,
    closed = false;
  const current = () => state.items.find((x) => x.ID === mode.value);
  function apply(s, id) {
    state = s;
    state.items ??= [];
    mode.querySelectorAll("[data-provider]").forEach((x) => x.remove());
    for (const p of state.items) {
      const el = new Option(p.Name + " · " + p.Model, p.ID);
      el.dataset.provider = "1";
      mode.add(el);
    }
    if (id !== undefined) {
      mode.value = id || "offline";
      mode.dispatchEvent(new Event("change"));
    }
  }
  api(endpoint, { Action: "list" })
    .then((s) => {
      if (!closed) apply(s);
    })
    .catch((e) => (notice.textContent = e.message));
  button.onclick = async () => {
    button.disabled = true;
    try {
      const s = await api(endpoint, { Action: "list" });
      if (!closed) {
        apply(s, current()?.ID);
        settings();
      }
    } catch (e) {
      notice.textContent = e.message;
    } finally {
      button.disabled = false;
    }
  };
  function settings() {
    const d = (dialog = modal(
      "问诊 API 设置",
      `
  <div class="qTabs"><button class="qTabModel" aria-pressed="true">模型服务</button><button class="qTabRest" aria-pressed="false">本机诊断 API</button></div>
  <section class="qForm">
    <div class="row"><select class="qSelected grow" aria-label="已有配置">${opt("", "＋ 新增配置") + state.items.map((p) => opt(p.ID, p.Name + " · " + p.Model)).join("")}</select><button class="qDelete" hidden>删除配置</button></div>
    <div class="qGrid">
      <label class="field">服务预设<select class="qPreset">${presets.map(([label], i) => opt(i, label)).join("")}</select></label>
      <label class="field">配置名称<input class="qName" placeholder="例如 机房推理服务器" maxlength="50"></label>
    </div>
    <label class="field">协议<select class="qProtocol">${opt("openai", "OpenAI 兼容 · Chat Completions") + opt("anthropic", "Anthropic · Messages")}</select></label>
    <label class="field">API 基址（含版本路径）<input class="qBase" spellcheck="false" placeholder="http://127.0.0.1:1234/v1" autocomplete="off"></label>
    <div class="qHttp" hidden>内网 HTTP 为明文传输，密钥和诊断信息可能被读取。建议改用 HTTPS。</div>
    <div class="qGrid qKeyRow"><label class="field">API Key · 仅限本次运行<input class="qKey" type="password" autocomplete="new-password" spellcheck="false"></label><label class="qForget" hidden><input type="checkbox"> 清除现有密钥</label></div>
    <div class="qGrid qKeyRow"><label class="field">模型 ID<input class="qID" spellcheck="false" placeholder="按服务商提供的 ID 填写"></label><button class="qModels">获取模型列表</button></div>
    <select aria-label="选择服务端模型" class="qChoice" hidden></select>
    <small>获取列表和测试连接会访问所填地址，不发送抓包信息。测试会发送一句简短请求，服务商可能计费。保存后，问诊时仍需逐次确认发送。</small>
    <div class="row"><button class="qTest">测试连接</button><span class="grow"></span><button class="primary qSave">保存并选用</button></div>
  </section>
  <section class="qAccess" hidden>
   <p>允许本机脚本提交经典 PCAP 与问题，获取离线诊断 JSON。脚本无法读取界面中的抓包或调用已配置的模型。</p>
   <div class="row"><b class="qActive grow"></b><button class="qRotate" hidden>更换令牌</button><button class="qToggle"></button></div>
   <div class="stack qAuth" hidden>
    <label class="field">POST 请求地址<input readonly class="qUrl"></label>
    <label class="field">Bearer 令牌<input type="password" readonly class="qToken" autocomplete="off"></label>
    <label><input type="checkbox" class="qReveal"> 显示令牌</label>
    <small>仅向可信程序提供令牌。使用 multipart/form-data 提交 pcap 文件和 question 文本。关闭接口或退出应用后，旧令牌失效。</small>
   </div>
   <small>只监听 127.0.0.1，程序启动时默认关闭。隐藏到托盘仍会运行。</small>
  </section>
  <div class="qStatus" role="status"></div>`,
    ));
    const $ = (s) => d.querySelector(".q" + s);
    const status = $("Status"),
      key = $("Key"),
      base = $("Base"),
      protocol = $("Protocol"),
      id = $("ID"),
      selected = $("Selected"),
      clear = $("Forget").querySelector("input");
    const ctl = new AbortController();
    d.onclose = () => {
      if (dialog === d) dialog = null;
      access = null;
      ctl.abort();
      key.value = $("Token").value = "";
    };
    let access,
      locked = false;
    async function run(fn) {
      if (locked) return;
      locked = true;
      const els = d.querySelectorAll(
        "section button,section input,section select,.qTabs button",
      );
      els.forEach((e) => (e.disabled = true));
      status.textContent = "正在处理…";
      try {
        await fn();
      } catch (e) {
        status.textContent = e.message;
      } finally {
        locked = false;
        els.forEach((e) => (e.disabled = false));
      }
    }
    function changed() {
      const p = state.items.find((x) => x.ID === selected.value);
      key.value = "";
      clear.checked = false;
      const keep =
        p &&
        state.hasKey[p.ID] &&
        base.value.trim() === p.Base &&
        protocol.value === p.Protocol;
      key.placeholder = keep ? "已设置，留空沿用" : "本机无鉴权服务可留空";
      $("Forget").hidden = !keep;
      $("Choice").hidden = true;
      $("Http").hidden = !plainWarning(base.value.trim());
      status.textContent = "";
    }
    function load() {
      const p = state.items.find((x) => x.ID === selected.value);
      base.value = p?.Base || "";
      $("Name").value = p?.Name || "";
      id.value = p?.Model || "";
      protocol.value = p?.Protocol || "openai";
      $("Preset").value = Math.max(
        0,
        presets.findIndex((x) => x[1] === base.value),
      );
      $("Delete").hidden = !p;
      $("Delete").textContent = "删除配置";
      changed();
    }
    selected.onchange = load;
    selected.value = current()?.ID || "";
    load();
    $("Preset").onchange = (e) => {
      const [name, url, type] = presets[e.target.value];
      base.value = url;
      protocol.value = type || "openai";
      $("Name").value = url ? name : "";
      id.value = "";
      changed();
    };
    base.oninput = protocol.onchange = () => {
      $("Preset").value = 0;
      changed();
    };
    clear.onchange = () => {
      if (clear.checked) key.value = "";
    };
    key.oninput = () => (clear.checked = false);
    $("Choice").onchange = (e) => {
      if (e.target.value) id.value = e.target.value;
    };
    function request(Action) {
      return api(
        endpoint,
        {
          Action,
          Key: key.value.trim(),
          Clear: clear.checked,
          Profile: {
            ID: selected.value,
            Name: $("Name").value.trim(),
            Protocol: protocol.value,
            Base: base.value.trim(),
            Model: id.value.trim(),
          },
        },
        ctl.signal,
      );
    }
    $("Models").onclick = () =>
      run(async () => {
        const ids = await request("models");
        $("Choice").innerHTML =
          opt("", "选择模型…") + ids.map((x) => opt(x)).join("");
        $("Choice").hidden = false;
        if (!id.value || ids.includes(id.value)) {
          id.value = id.value || ids[0];
          $("Choice").value = id.value;
        }
        status.textContent =
          "已获取 " + ids.length + " 个模型，请选择支持对话的模型。";
      });
    $("Test").onclick = () =>
      run(async () => {
        await request("test");
        status.textContent = "连接成功，模型已返回文本。";
      });
    $("Save").onclick = () =>
      run(async () => {
        const s = await request("save");
        apply(s, s.id);
        d.close();
      });
    $("Delete").onclick = () => {
      if ($("Delete").textContent === "删除配置") {
        $("Delete").textContent = "确认删除";
        return;
      }
      run(async () => {
        apply(await request("delete"), "");
        d.close();
      });
    };
    function manage(Action) {
      run(async () => {
        access = await api("/diag/access", { Action }, ctl.signal);
        $("Auth").hidden = $("Rotate").hidden = !access.token;
        $("Token").type = "password";
        $("Reveal").checked = false;
        $("Token").value = access.token;
        $("Url").value = access.url;
        $("Active").textContent = access.token
          ? "本机接口已启用"
          : "本机接口已关闭";
        $("Toggle").textContent = access.token ? "关闭接口" : "启用接口";
        $("Toggle").classList.toggle("primary", !access.token);
        status.textContent = "";
      });
    }
    $("Reveal").onchange = (e) =>
      ($("Token").type = e.target.checked ? "text" : "password");
    $("Toggle").onclick = () => manage(access?.token ? "disable" : "enable");
    $("Rotate").onclick = () => manage("rotate");
    function tab(rest) {
      $("Access").hidden = !rest;
      $("Form").hidden = rest;
      $("TabModel").setAttribute("aria-pressed", !rest);
      $("TabRest").setAttribute("aria-pressed", rest);
      status.textContent = "";
      if (rest) manage("status");
    }
    $("TabModel").onclick = () => tab(false);
    $("TabRest").onclick = () => tab(true);
    d.showModal();
  }
  return {
    current,
    hasKey: () => !!state.hasKey[mode.value],
    close() {
      closed = true;
      dialog?.close();
    },
  };
}

export async function interpret(request, signal) {
  const preview = await api("/diag/preview", request, signal);
  if (signal.aborted) return;
  const payload = JSON.parse(preview.Body);
  const content = payload.messages.at(-1).content;
  const { 当前问题: question, 包头统计及代表包: a } = JSON.parse(content);
  const summary = [
    question,
    a.Scope + " · 匹配 " + a.Matched + " / " + a.Analyzed + " 包",
    ...(a.Findings.some((f) => f.Title === a.Summary) ? [] : [a.Summary]),
    ...a.Findings.map(
      (f) =>
        f.Title +
        "　" +
        f.Fact +
        " " +
        (f.Evidence || [])
          .map((p) => "#" + p.ID + " " + p.Src + " → " + p.Dst)
          .join("　"),
    ),
    a.Limit,
  ].join("\n\n");
  const d = modal(
    "确认发送给模型",
    `
 <div class="qTarget"><b>${esc(payload.model)}</b><div>${esc(preview.Endpoint)}</div></div>
 <div class="qForm">
 ${plainWarning(preview.Endpoint) ? '<div class="qHttp">内网 HTTP 为明文传输，建议使用 HTTPS。</div>' : ""}
 <p>仅发送本轮问题和离线分析摘要，含端口、时间与代表包头。请检查自由文本中的敏感内容。服务商可能记录请求并计费。</p>
 ${preview.Aliases?.length ? `<details><summary>主机编号对照 · 仅本机可见</summary><p>${esc(preview.Aliases.join("　"))}</p></details>` : ""}
 <pre class="qPreview">${esc(summary)}</pre>
 <details><summary>查看全部诊断数据</summary><pre>${esc(content)}</pre></details>
 <details><summary>查看完整请求体（含系统提示词）</summary><pre>${esc(preview.Body)}</pre></details>
 <div class="row"><small class="grow">3 分钟内有效 · 不上传 PCAP</small><button class="qCancel">仅看离线结果</button><button class="primary qConfirm">确认发送</button></div>
 </div>`,
  );
  const confirm = await new Promise((resolve) => {
    const cancel = () => d.close();
    signal.addEventListener("abort", cancel, { once: true });
    d.onclose = () => {
      signal.removeEventListener("abort", cancel);
      resolve(d.returnValue === "yes" && !signal.aborted);
    };
    d.querySelector(".qCancel").onclick = cancel;
    d.querySelector(".qConfirm").onclick = () => d.close("yes");
    d.showModal();
  });
  const reply = await api(
    "/diag/interpret",
    { Ticket: preview.Ticket, Confirm: confirm },
    confirm ? signal : undefined,
  );
  if (confirm) return { ...reply, aliases: preview.Aliases };
}
