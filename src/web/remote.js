import { sshFiles } from "./ssh-files.js";
import { terminalClipboard } from "./terminal-clipboard.js";
import { terminalLibrary, sameDestination } from "./terminal-library.js";
import { api, field, opt, busy, toast } from "./lib.js";
import { icon as I } from "./icons.js";

const kinds = [
  ["ssh", "SSH 终端", "square-terminal"],
  ["serial", "串口 Console", "cable"],
  ["telnet", "Telnet", "terminal"],
  ["desktop", "远程桌面", "monitor"],
];
const colors = {
  background: "#101e30",
  foreground: "#dae6f1",
  cursor: "#47e1c1",
  selectionBackground: "#365b7b",
};
function terminalDecoder(encoding) {
  if (!encoding.Upper) return new TextDecoder(encoding.ID);
  const table = Array.from(encoding.Upper);
  return {
    decode(data) {
      let text = "";
      for (const byte of new Uint8Array(data))
        text += byte < 128 ? String.fromCharCode(byte) : table[byte - 128];
      return text;
    },
  };
}

const input = (name, props = "") =>
  `<input name="${name}" autocomplete="off" spellcheck="false" ${props}>`;
const select = (name, rows) =>
  `<select name="${name}">${rows.map((x) => (Array.isArray(x) ? opt(...x) : opt(x))).join("")}</select>`;
const address = (port) =>
  field(
    "主机地址",
    input("Host", 'placeholder="IP 或域名" required maxlength="253"'),
  ) +
  field(
    "端口",
    input("Port", `type="number" min="1" max="65535" value="${port}" required`),
  );
const request = (q, signal) => api("/remote", q, signal);
const loginBar = (
  desktop = false,
) => `<div class="rc-login row" hidden>${I("shield-check", 16)}
  <span class="grow"></span><button type="button" data-login="user">${desktop ? "复制" : "发送"}账号</button>
  <button type="button" data-login="password">${desktop ? "复制" : "发送"}密码</button></div>`;
function savedLogin(box, profile, config, send) {
  const row = box.querySelector(".rc-login"),
    desktop = !!box.querySelector(".rc-desktop");
  let saved = profile;
  const action = async (field) => {
    if (!sameDestination(saved, config())) throw Error("请核对已保存的设备");
    if (
      field === "password" &&
      !confirm(
        desktop
          ? "将密码复制到系统剪贴板？其他应用可能读取它。请在核对远端身份后粘贴，保持 NetDesk 运行，20 秒后将尝试清除未被替换的内容。"
          : "确认当前是「" +
              saved.Name +
              "」的密码提示符？将直接发送密码并回车。Telnet 和串口不加密，设备回显可能暴露密码。",
      )
    )
      return;
    await send({
      Op: (desktop ? "copy-" : "send-") + field,
      ProfileID: saved.ID,
      User: saved.User || "",
    });
  };
  for (const b of row.querySelectorAll("button"))
    b.onclick = busy(b, () => action(b.dataset.login));
  const sync = (next = saved, enabled = true) => {
    saved = next;
    row.hidden =
      !(saved?.Saved || saved?.User) || !sameDestination(saved, config());
    if (row.hidden) return;
    row.querySelector("span").textContent = [
      saved.User,
      saved.Saved ? "密码已保存" : "",
    ]
      .filter(Boolean)
      .join(" · ");
    for (const b of row.querySelectorAll("button")) {
      b.hidden = b.dataset.login === "user" ? !saved.User : !saved.Saved;
      b.disabled = !enabled;
    }
  };
  return sync;
}
const quick = `<div class="rc-tabs" role="group" aria-label="连接类型">${kinds.map(([k, name, icon]) => `<button data-mode="${k}">${I(icon, 18)}${name}<i hidden></i></button>`).join("")}</div>`;
let workspace;
export function remote(el, info, focus, rows) {
  if (!workspace) workspace = createWorkspace(info);
  el.append(workspace.root);
  workspace.show(focus);
  if (rows) workspace.importRows(rows);
  return () => {
    for (const el of workspace.root.querySelectorAll(
      "input[type=password],input[type=file]",
    ))
      el.value = "";
    workspace.root.remove();
  };
}

function createWorkspace(info) {
  const root = document.createElement("div");
  root.className = "rc stack";
  root.innerHTML = `<div class="row between rc-nav">${quick}<div class="row"><button class="rb-toggle">${I("panel-left", 16)} 终端库</button><button class="primary rc-add">${I("plus", 16)} 新建会话</button></div></div>
    <div class="rb-layout">
      <section class="rb-side card" aria-label="终端库"></section>
      <div class="rb-main stack"><div class="rc-bar"><div class="rc-sessions" role="group" aria-label="会话标签"></div>
      <button class="rc-save">${I("save", 15)} 保存终端</button></div></div>
    </div>`;
  const bar = root.querySelector(".rc-sessions"),
    add = root.querySelector(".rc-add"),
    groups = new Map(),
    names = { ssh: "SSH", serial: "串口", telnet: "Telnet", desktop: "桌面" };
  let current = "ssh",
    library;

  function refresh(group) {
    group.button.querySelector("i").hidden = !group.items.some(
      (item) => item.connected,
    );
    for (const item of group.items) {
      const address =
        item.target ||
        item.box.querySelector("[name=Host],[name=Device]")?.value.trim();
      const label =
        item.name ||
        names[group.key] + " " + item.num + (address ? " · " + address : "");
      item.select.querySelector("span").textContent = label;
      item.select.title =
        (item.name && address ? label + " · " + address : label) +
        " · 双击重命名";
      item.close.setAttribute("aria-label", "关闭 " + label);
      item.chip.classList.toggle("connected", !!item.connected);
      item.select.setAttribute("aria-pressed", String(item === group.active));
      item.chip.hidden = group.key !== current;
      item.box.hidden = group.key !== current || item !== group.active;
    }
    if (group.key === current && group.active) revealTab(group.active);
  }

  function revealTab(item) {
    if (
      item.chip.offsetLeft < bar.scrollLeft ||
      item.chip.offsetLeft + item.chip.offsetWidth >
        bar.scrollLeft + bar.clientWidth
    )
      bar.scrollLeft = item.chip.offsetLeft - 6;
  }
  new ResizeObserver(() => {
    const item = groups.get(current)?.active;
    if (item && bar.clientWidth) revealTab(item);
  }).observe(bar);

  function select(group, item) {
    current = group.key;
    group.active = item;
    for (const g of groups.values()) {
      g.button.setAttribute("aria-pressed", String(g === group));
      refresh(g);
    }
    add.title = "新建" + names[current] + "会话";
    item.panel.show();
    library?.mark();
  }

  function renameTab(group, item) {
    const dialog = document.createElement("dialog");
    dialog.className = "rc-rename";
    dialog.innerHTML = `<form class="stack" method="dialog">
      <h3>重命名会话</h3>
      <label class="field">会话名称<input name="Alias" placeholder="留空恢复默认名称" maxlength="128" autocomplete="off" autofocus></label>
      <small>仅修改当前标签和工作台任务。要长期保留，请再点击「保存终端」。</small>
      <div class="row"><span class="grow"></span><button type="button">取消</button><button class="primary">确定</button></div></form>`;
    const input = dialog.querySelector("input");
    input.value = item.name;
    dialog.querySelector('button[type="button"]').onclick = () =>
      dialog.close();
    dialog.querySelector("form").onsubmit = (e) => {
      e.preventDefault();
      item.alias = input.value.trim();
      item.panel.rename?.(item.name);
      refresh(group);
      dialog.close();
    };
    dialog.onclose = () => {
      dialog.remove();
      item.panel.show();
    };
    root.append(dialog);
    dialog.showModal();
    input.select();
  }

  function create(group, profile) {
    const box = document.createElement("div");
    box.className = "stack";
    box.dataset.panel = group.key;
    box.hidden = true;
    root.querySelector(".rb-main").append(box);
    const chip = document.createElement("div");
    chip.className = "rc-chip";
    chip.innerHTML = `<button class="rc-select"><i></i><span></span></button>
      <button class="rc-close" title="关闭会话">${I("x", 13)}</button>`;
    bar.append(chip);
    const item = {
      box,
      chip,
      num: ++group.count,
      profileID: profile?.ID,
      profileName: profile?.Name || "",
      alias: "",
      get name() {
        return this.alias || this.profileName;
      },
      select: chip.querySelector(".rc-select"),
      close: chip.querySelector(".rc-close"),
    };
    const changed = (session, target = "") => {
      item.target = target;
      item.connected = !!session?.id;
      item.focus = session?.focus;
      if (group.items.includes(item)) refresh(group);
    };
    group.items.push(item);
    item.panel =
      group.key === "desktop"
        ? desktopPanel(box, info, profile)
        : terminalPanel(box, group.key, changed, item, profile, info);
    box.querySelector("form").addEventListener("input", (e) => {
      if (["Host", "Device"].includes(e.target.name)) refresh(group);
    });
    item.select.onclick = () => select(group, item);
    item.select.ondblclick = () => renameTab(group, item);
    item.select.onkeydown = (e) => {
      if (e.key === "F2") {
        e.preventDefault();
        renameTab(group, item);
      }
    };
    item.close.onclick = () => {
      if (item.panel.busy?.() && !confirm("关闭此标签并断开当前会话？")) return;
      const index = group.items.indexOf(item);
      group.items.splice(index, 1);
      item.panel.dispose?.();
      chip.remove();
      box.remove();
      if (!group.items.length) create(group);
      else
        select(
          group,
          item === group.active
            ? group.items[Math.min(index, group.items.length - 1)]
            : group.active,
        );
    };
    select(group, item);
  }

  for (const [key] of kinds) {
    const button = root.querySelector(`[data-mode="${key}"]`);
    const group = { key, button, count: 0, items: [] };
    groups.set(key, group);
    button.onclick = () => show(key);
  }
  add.onclick = () => create(groups.get(current));
  function show(focus) {
    for (const group of groups.values()) {
      const item = focus && group.items.find((i) => i.focus === focus);
      if (item) return select(group, item);
    }
    const group = groups.get(focus) || groups.get(current);
    if (group.active) select(group, group.active);
    else create(group);
  }
  library = terminalLibrary(root, info, {
    active: () => groups.get(current).active,
    open(profile, another) {
      const group = groups.get(
        ["rdp", "vnc"].includes(profile.Kind) ? "desktop" : profile.Kind,
      );
      const existing = group.items.find((i) => i.profileID === profile.ID);
      if (existing && !another) select(group, existing);
      else create(group, profile);
    },
    updated(profiles) {
      const byID = new Map(profiles.map((p) => [p.ID, p]));
      for (const g of groups.values()) {
        for (const item of g.items) {
          if (!item.profileID) continue;
          const profile = byID.get(item.profileID);
          item.panel.credentials(profile || null);
          if (!profile) {
            item.profileID = "";
            continue;
          }
          if (item.profileName === profile.Name) continue;
          item.profileName = profile.Name;
          item.panel.rename?.(item.name);
        }
        refresh(g);
      }
    },
  });
  return { root, show, importRows: library.importRows };
}

function terminalPanel(box, kind, changed, item, profile, info) {
  const ssh = kind === "ssh",
    serial = kind === "serial",
    name = ssh ? "SSH" : serial ? "串口" : "Telnet";
  const get = (s) => box.querySelector(s);
  box.innerHTML = `<form class="card rc-form" autocomplete="off">
    <div class="rc-grid ${kind}">
      ${
        ssh
          ? address(22) +
            field(
              "用户名",
              input("User", 'placeholder="用户名" required maxlength="128"'),
            ) +
            field(
              "登录方式",
              select("Auth", [
                ["password", "密码"],
                ["key", "SSH 私钥"],
              ]),
            ) +
            field(
              "密码",
              input(
                "Password",
                'type="password" autocomplete="new-password" maxlength="2048" required placeholder="登录密码"',
              ),
            )
          : !serial
            ? address(23)
            : field(
                "串口设备",
                '<div class="rc-device"><select name="Device" required aria-label="串口设备"></select><button type="button" class="rc-reload" title="刷新串口" aria-label="刷新串口">' +
                  I("refresh-cw") +
                  "</button></div>",
              ) +
              field(
                "波特率",
                select(
                  "Baud",
                  [
                    9600, 115200, 57600, 38400, 19200, 4800, 2400, 1200, 600,
                    300, 230400, 460800, 921600,
                  ],
                ),
              ) +
              field("数据位", select("Bits", [8, 7, 6, 5])) +
              field(
                "校验位",
                select("Parity", [
                  ["none", "无"],
                  ["odd", "奇校验"],
                  ["even", "偶校验"],
                ]),
              ) +
              field("停止位", select("Stops", [1, 2]))
      }
      <button class="primary rc-start" type="submit">${I("plug-zap")} 连接</button>
    </div>
    ${ssh ? '<label hidden class="rc-file">私钥文件 <input type="file" name="Key"> <small>支持 OpenSSH / PEM，最大 128 KiB</small></label>' : ""}
    <div class="rc-footer">
      ${I(ssh ? "shield-check" : serial ? "cable" : "terminal", 15)}
      <small class="grow rc-hint">${ssh ? "首次连接请核对主机指纹。点击「保存终端」可记住密码。" : !serial ? "Telnet 明文传输账号、密码及命令。仅用于受信任的管理网，在终端提示后登录。" : "连接 USB 转串口线后刷新列表。常用配置 9600 / 8 / N / 1，无流控。"}</small>
      ${ssh ? "" : '<label>回车发送 <select name="EOL"><option>CR</option><option>CRLF</option><option>LF</option></select></label><label><input type="checkbox" name="Echo"> 本地回显</label>'}
    </div>
    ${ssh ? "" : loginBar()}
    <div class="rc-err" role="alert"></div>
  </form>
  <div class="rc-console">
    <div class="rc-tools">
      ${I("terminal", 18)}<b>${name}</b><span class="rc-state">未连接</span>
      <span class="grow rc-target"></span>
      <label>编码 <select class="rc-code" aria-label="终端编码"></select></label>
      ${ssh ? '<button class="rc-files" disabled title="拖入文件或选择文件上传，浏览远端文件并下载">文件传输</button>' : ""}
      <span class="rc-clipboard"><button class="rc-copy" title="复制选区 · ⌘C 或 Ctrl+Shift+C" disabled>复制</button>
      <button class="rc-paste" title="粘贴纯文本 · ⌘V 或 Ctrl+Shift+V" disabled>粘贴</button></span>
      <button class="rc-clear" title="清除终端内容">清屏</button>
      <button class="rc-expand" title="切换专注模式">放大</button>
    </div>
    <div class="rc-display">
      <div class="rc-screen"></div>
      <div class="rc-idle">
        <span>${I(ssh ? "square-terminal" : serial ? "cable" : "terminal", 32)}</span>
        <b>等待 ${name} 连接</b>
        <small>${ssh ? "填写主机地址和登录信息后连接" : !serial ? "输入设备地址和端口，连接后在终端登录" : "选择 Console 线对应的串口和设备波特率"}</small>
      </div>
    </div>
    <div class="rc-status"><span>${ssh ? "SSH 2" : serial ? "Serial" : "Telnet"} · xterm</span><span class="rc-dims"></span>
    <span class="grow"></span>${ssh ? "可拖入文件上传 · " : ""}选中文字后复制 · 无选区时 Ctrl+C 发送中断</div>
  </div>`;
  const form = get("form"),
    f = form.elements,
    start = get(".rc-start"),
    status = get(".rc-state"),
    code = get(".rc-code"),
    error = get(".rc-err"),
    screen = get(".rc-screen"),
    idle = get(".rc-idle");
  let term, fit, session, decoder, observer;
  const files = ssh ? sshFiles(box, () => session) : null;
  const system = info.SystemCharset;
  const encodings = new Map(info.Encodings.map((c) => [c.ID, c]));
  const charset = () => (code.value === "default" ? system : code.value);
  const label = encodings.get(system).Label.split(/[（/]/)[0].trim();
  code.add(new Option("SecureCRT Default · " + label, "default"));
  let group;
  for (const { ID, Label, Group } of info.Encodings) {
    if (group?.label !== Group) {
      group = document.createElement("optgroup");
      group.label = Group;
      code.append(group);
    }
    group.append(new Option(Label, ID));
  }
  const resetDecoder = () => {
    decoder = terminalDecoder(encodings.get(charset()));
    code.title = code.selectedOptions[0].textContent;
  };
  if (kind === "telnet") f.EOL.value = "CRLF";
  let preferredDevice = profile?.Device || "";
  if (profile) {
    if (serial) {
      for (const k of ["Baud", "Bits", "Stops", "Parity"])
        f[k].value = profile[k];
      if (preferredDevice) f.Device.innerHTML = opt(preferredDevice);
    } else {
      f.Host.value = profile.Host;
      f.Port.value = profile.Port;
      if (ssh) {
        f.User.value = profile.User || "";
        f.Auth.value = profile.Auth;
      }
    }
    if (!ssh) {
      f.EOL.value = profile.EOL;
      f.Echo.checked = !!profile.Echo;
    }
    code.value = profile.Charset;
  }
  resetDecoder();
  code.onchange = () => {
    resetDecoder();
    error.textContent = "";
    if (session?.id) term.focus();
  };
  async function options() {
    const data = await request({ Op: "options" });
    if (!serial || session || disposed) return;
    const prev = f.Device.value || preferredDevice;
    const ports = data.Ports || [];
    f.Device.innerHTML =
      opt("", ports.length ? "选择串口设备" : "未发现串口") +
      ports.map((p) => opt(p)).join("");
    if (ports.includes(prev)) f.Device.value = prev;
    else if (prev) {
      preferredDevice = prev;
      credentials();
      error.textContent = "原串口 " + prev + " 当前不可用，请重新选择或刷新。";
      return;
    } else if (!profile) {
      const usb = ports.find((p) => /cu\.(usb|wch|slab)|^COM\d+$/i.test(p));
      if (usb) f.Device.value = usb;
    }
    error.textContent = data.Note || "";
    credentials();
  }
  let saved = profile;
  const syncLogin = ssh
    ? null
    : savedLogin(
        box,
        profile,
        () =>
          serial
            ? { Kind: kind, Device: f.Device.value }
            : { Kind: kind, Host: f.Host.value, Port: +f.Port.value },
        async (params) => {
          const s = session;
          if (!s?.id) throw Error("请先连接设备");
          const q = {
            ...params,
            ID: s.id,
            EOL: f.EOL.value,
            Charset: charset(),
          };
          const pending = s.input.then(() => {
            if (!s.ctl.signal.aborted && session === s)
              return request(q, s.ctl.signal);
          });
          s.input = pending.catch(() => {});
          await pending;
          if (s === session) term.focus();
        },
      );
  function useSaved() {
    return (
      ssh &&
      saved?.Saved &&
      f.Auth.value === "password" &&
      f.User.value.trim() === saved.User &&
      sameDestination(saved, {
        Kind: kind,
        Host: f.Host.value,
        Port: +f.Port.value,
        Auth: f.Auth.value,
      })
    );
  }
  function credentials(next = saved) {
    if (
      ssh &&
      !session &&
      next &&
      next.User !== saved?.User &&
      (!saved || f.User.value.trim() === (saved.User || ""))
    ) {
      f.User.value = next.User || "";
      f.Password.value = "";
    }
    saved = next;
    if (ssh) {
      const key = f.Auth.value === "key";
      f.Password.required = !key && !useSaved();
      f.Password.placeholder = key
        ? "未加密时留空"
        : useSaved()
          ? "已保存 · 留空使用"
          : "登录密码";
      get(".rc-hint").textContent = useSaved()
        ? "已保存密码，留空即可登录。填写新密码仅用于本次连接。"
        : key
          ? "私钥和口令仅用于本次连接。"
          : "首次连接请核对主机指纹。点击「保存终端」可记住密码。";
    } else syncLogin(saved, !!session?.id);
  }
  form.addEventListener("input", (e) => {
    if (["Host", "Port", "User", "Device"].includes(e.target.name)) {
      if (ssh) f.Password.value = "";
      credentials();
    }
  });
  if (ssh) {
    f.Auth.onchange = () => {
      const key = f.Auth.value === "key";
      get(".rc-file").hidden = !key;
      f.Key.required = key;
      f.Password.required = !key;
      f.Password.previousElementSibling.textContent = key ? "私钥口令" : "密码";
      f.Password.placeholder = key ? "未加密时留空" : "登录密码";
      f.Password.value = f.Key.value = "";
      credentials();
    };
    if (profile) f.Auth.onchange();
  } else if (serial) {
    f.Device.onchange = () => {
      preferredDevice = f.Device.value;
      credentials();
      error.textContent = "";
    };
    const reload = get(".rc-reload");
    reload.onclick = busy(reload, options);
  }
  credentials();
  function setState(tag, target = "") {
    credentials();
    files?.(!!session?.id);
    status.textContent = tag;
    get(".rc-paste").disabled = !session?.id;
    status.classList.toggle("active", !!session?.id);
    changed(session, target);
    get(".rc-target").textContent = target;
    start.innerHTML = session
      ? session.id
        ? "断开连接"
        : "取消连接"
      : I("plug-zap") + " 连接";
    start.className = "rc-start " + (session ? "danger" : "primary");
    for (const x of get(".rc-grid").querySelectorAll("input,select,.rc-reload"))
      x.disabled = !!session;
    if (ssh) f.Key.disabled = !!session;
  }
  function dimensions() {
    if (!term || !screen.clientWidth || !screen.clientHeight) return;
    fit.fit();
    get(".rc-dims").textContent = term.cols + " × " + term.rows;
  }
  function init() {
    if (term) return;
    term = new window.Terminal({
      cursorBlink: true,
      scrollback: 3000,
      fontSize: 14,
      lineHeight: 1.24,
      fontFamily: '"SF Mono", Menlo, Consolas, monospace',
      theme: colors,
      allowProposedApi: false,
      disableStdin: true,
      linkHandler: { activate: () => {}, allowNonHttpProtocols: false },
    });
    fit = new window.FitAddon.FitAddon();
    term.loadAddon(fit);
    term.open(screen);
    terminalClipboard(box, term, () => session);
    term.parser.registerOscHandler(52, () => true);
    term.onData((text) => {
      const s = session;
      if (!s?.id) return;
      if (!ssh) {
        if (text.includes("\r"))
          text = text.replace(
            /\r\n?/g,
            { CR: "\r", LF: "\n", CRLF: "\r\n" }[f.EOL.value],
          );
        if (f.Echo.checked) term.write(text);
      }
      const Charset = charset();
      s.input = s.input
        .then(async () => {
          if (session !== s || !s.id) return;
          await request(
            { Op: "write", ID: s.id, Charset, Text: text },
            s.ctl.signal,
          );
        })
        .catch((e) => {
          if (session === s && !s.ctl.signal.aborted)
            error.textContent = e.message;
        });
    });
    term.onResize(({ cols, rows }) => {
      if (!serial && session?.id)
        request({ Op: "resize", ID: session.id, Cols: cols, Rows: rows }).catch(
          () => {},
        );
    });
    observer = new ResizeObserver(dimensions);
    observer.observe(screen);
    dimensions();
  }
  function clear() {
    term?.reset();
    term?.clear();
    if (!session) idle.hidden = false;
  }
  get(".rc-clear").onclick = clear;
  get(".rc-expand").onclick = (e) => {
    const full = box.classList.toggle("expanded");
    e.currentTarget.textContent = full ? "还原" : "放大";
    (full ? get(".rc-console") : box.parentElement).scrollIntoView({
      block: "start",
    });
    dimensions();
    if (session?.id) term.focus();
  };
  async function run(s) {
    const signal = s.ctl.signal;
    const q = {
      Op: "open",
      Kind: kind,
      Label: item.name,
      Cols: term.cols,
      Rows: term.rows,
    };
    let result;
    try {
      if (ssh) {
        Object.assign(q, {
          Host: f.Host.value,
          Port: +f.Port.value,
          User: f.User.value,
          Auth: f.Auth.value,
          Password: f.Password.value,
          ProfileID: !f.Password.value && useSaved() ? saved.ID : undefined,
        });
        if (q.Auth === "key") {
          const file = f.Key.files[0];
          if (!file || file.size > 131072)
            throw Error("请使用不超过 128 KiB 的 SSH 私钥");
          q.Key = await file.text();
        }
      } else if (!serial) {
        q.Host = f.Host.value;
        q.Port = +f.Port.value;
      } else
        Object.assign(q, {
          Device: f.Device.value,
          Baud: +f.Baud.value,
          Bits: +f.Bits.value,
          Parity: f.Parity.value,
          Stops: +f.Stops.value,
        });
      result = await request(q, signal);
      if (result.Fingerprint && !signal.aborted) {
        if (result.Previous) {
          if (
            confirm(
              "主机指纹已改变，已阻止登录。\n" +
                result.Address +
                "\n旧指纹  " +
                result.Previous +
                "\n新指纹  " +
                result.Fingerprint +
                "\n\n仅在管理员确认设备已更换密钥后，才可移除旧指纹。现在移除吗？",
            )
          ) {
            await request(
              {
                Op: "forget",
                Host: q.Host,
                Port: q.Port,
                Fingerprint: result.Previous,
              },
              signal,
            );
            throw Error("旧指纹已移除。请重新连接并核对新指纹。");
          }
          throw Error("主机指纹不符，已阻止登录。");
        }
        if (
          !confirm(
            "首次连接 " +
              result.Address +
              "\n" +
              result.Algorithm +
              "\n" +
              result.Fingerprint +
              "\n\n请与设备管理员提供的 SHA-256 指纹核对。确认一致并在登录成功后保存？",
          )
        )
          return;
        result = await request(
          { ...q, Fingerprint: result.Fingerprint },
          signal,
        );
      }
      if (!result.ID) throw Error("主机指纹发生变化，请重新连接");
    } finally {
      delete q.Password;
      delete q.Key;
      if (ssh) f.Password.value = f.Key.value = "";
    }
    if (signal.aborted) {
      request({ Op: "close", ID: result.ID }).catch(() => {});
      return;
    }
    s.id = result.ID;
    s.target = result.Target;
    s.focus = result.Focus;
    if (q.Label !== item.name)
      request({ Op: "label", ID: s.id, Label: item.name }).catch(() => {});
    if (signal.aborted) return;
    await new Promise((resolve, reject) => {
      const socket = new WebSocket(
        "ws://" + location.host + "/terminal-stream",
      );
      socket.binaryType = "arraybuffer";
      let ready = false;
      const stop = () => socket.close();
      signal.addEventListener("abort", stop, { once: true });
      socket.onopen = () => {
        if (signal.aborted) return stop();
        socket.send(JSON.stringify({ ID: s.id, Key: location.hash.slice(1) }));
      };
      socket.onmessage = ({ data }) => {
        if (signal.aborted) return;
        if (!ready) {
          if (data !== "ready") return stop();
          ready = true;
          clear();
          idle.hidden = true;
          resetDecoder();
          term.options.disableStdin = false;
          setState("已连接", result.Target);
          if (screen.clientWidth) term.focus();
          return;
        }
        const ack = () => {
          if (socket.readyState === WebSocket.OPEN) socket.send("ack");
        };
        const text = decoder.decode(data, { stream: true });
        if (text) term.write(text, ack);
        else ack();
      };
      socket.onclose = () => {
        signal.removeEventListener("abort", stop);
        if (!signal.aborted) {
          if (!ready)
            return reject(Error("未能打开终端数据通道，请重新连接。"));
          term.write(decoder.decode());
          error.textContent = "连接已结束，请检查设备或重新连接。";
        }
        resolve();
      };
    });
  }
  form.onsubmit = async (e) => {
    e.preventDefault();
    if (session) {
      session.ctl.abort();
      return;
    }
    init();
    error.textContent = "";
    const s = (session = {
      ctl: new AbortController(),
      input: Promise.resolve(),
    });
    setState("正在连接");
    try {
      await run(s);
    } catch (e) {
      if (!s.ctl.signal.aborted) error.textContent = e.message;
    } finally {
      if (s.id) await request({ Op: "close", ID: s.id }).catch(() => {});
      session = null;
      if (disposed) return;
      term.options.disableStdin = true;
      setState(s.id ? "已断开" : "未连接");
    }
  };
  let disposed = false;
  return {
    credentials,
    snapshot() {
      const p = { Kind: kind, Charset: code.value };
      if (!serial) {
        p.Host = f.Host.value.trim();
        p.Port = +f.Port.value;
      }
      if (ssh) {
        p.User = f.User.value.trim();
        p.Auth = f.Auth.value;
      } else {
        p.EOL = f.EOL.value;
        p.Echo = f.Echo.checked;
      }
      if (serial)
        Object.assign(p, {
          Device: f.Device.value || preferredDevice,
          Baud: +f.Baud.value,
          Bits: +f.Bits.value,
          Parity: f.Parity.value,
          Stops: +f.Stops.value,
        });
      return p;
    },
    rename(Label) {
      if (session?.id)
        request({ Op: "label", ID: session.id, Label }).catch((e) =>
          toast(e.message),
        );
    },
    busy: () => !!session,
    dispose() {
      disposed = true;
      session?.ctl.abort();
      observer?.disconnect();
      term?.dispose();
    },
    show() {
      if (serial && !session)
        options().catch((e) => {
          error.textContent = e.message;
        });
      init();
      dimensions();
      if (session?.id) term.focus();
    },
  };
}

function desktopPanel(box, info, profile) {
  const mac = info.OS === "darwin";
  box.innerHTML = `<div class="rc-desktop">
    <form class="stack card">
      <h3>远程桌面连接</h3>
      ${field("连接方式", select("Kind", [["rdp", "RDP · Windows 远程桌面"], ...(mac ? [["vnc", "VNC · macOS 屏幕共享"]] : [])]))}
      <div class="rc-host">${address(3389)}</div>
      ${loginBar(true)}
      ${field("显示方式", select("Display", [["full", "全屏"], "1280x720", "1600x900", "1920x1080"]))}
      <label class="rc-share"><input type="checkbox" name="Clipboard"> 共享剪贴板
      <small>仅对可信主机开启。远端可能读取本机复制的内容。</small></label>
      <div class="row"><button type="submit" class="primary">${I("monitor")} 打开远程桌面</button><button type="button" class="rc-export">${I("download")} 导出 RDP 文件</button></div>
      <div class="rc-message" role="status"></div>
    </form>
    <section class="card stack">
      <div class="rc-pair">${I("monitor", 44)}<span></span>${I("shield-check", 26)}<span></span>${I("monitor", 44)}</div>
      <h3></h3><p></p>
      <p>点击「新建会话」可分别配置多台主机，同时打开多个桌面。关闭标签不关闭外部客户端。请确认目标已开启对应服务。点击「保存终端」可记住账号和密码。请在客户端核对远端身份后手动粘贴登录，密码不会写入 RDP 文件。退出时请在客户端中断开会话。</p>
      ${mac ? '<div><button class="rc-store text">在 App Store 查看 Windows App ↗</button></div>' : ""}
    </section></div>`;
  const form = box.querySelector("form"),
    f = form.elements,
    msg = box.querySelector(".rc-message"),
    download = box.querySelector(".rc-export"),
    store = box.querySelector(".rc-store");
  function mode() {
    const rdp = f.Kind.value === "rdp";
    f.Port.value = rdp ? 3389 : 5900;
    f.Display.parentElement.hidden =
      f.Clipboard.parentElement.hidden =
      download.hidden =
        !rdp;
    f.Clipboard.checked = false;
    if (store) store.hidden = !rdp;
    box.querySelector("section h3").textContent = rdp
      ? mac
        ? "使用 Microsoft Windows App"
        : "使用系统远程桌面连接"
      : "使用 macOS 屏幕共享";
    box.querySelector("section p").textContent = rdp
      ? mac
        ? "需要先安装 Windows App，也可导出不含密码的 .rdp 文件，使用兼容客户端打开。"
        : "通过系统自带的 mstsc.exe 打开独立窗口。也可保存不含密码的 .rdp 文件。"
      : "调用系统自带的屏幕共享应用。仅在可信网络或 VPN 中使用。";
    msg.textContent = "";
  }
  if (profile) f.Kind.value = profile.Kind;
  f.Kind.onchange = mode;
  mode();
  if (profile) {
    f.Host.value = profile.Host;
    f.Port.value = profile.Port;
    f.Display.value = profile.Display;
    f.Clipboard.checked = profile.Kind === "rdp" && !!profile.Clipboard;
  }
  const credentials = savedLogin(
    box,
    profile,
    () => ({ Kind: f.Kind.value, Host: f.Host.value, Port: +f.Port.value }),
    async (params) => {
      await request({
        ...params,
        Kind: f.Kind.value,
        Host: f.Host.value,
        Port: +f.Port.value,
      });
      msg.classList.remove("bad");
      msg.textContent = "已复制。请在 20 秒内粘贴到确认过的客户端。";
    },
  );
  form.addEventListener("input", (e) => {
    if (["Host", "Port"].includes(e.target.name)) f.Clipboard.checked = false;
    credentials();
  });
  f.Kind.onchange = () => {
    mode();
    credentials();
  };
  credentials();
  async function launch(op) {
    if (!form.reportValidity()) return;
    msg.textContent = "";
    try {
      const value = await request({
        Op: op,
        Host: f.Host.value,
        Port: +f.Port.value,
        Kind: f.Kind.value,
        Display: f.Display.value,
        Clipboard: f.Kind.value === "rdp" && f.Clipboard.checked,
      });
      msg.textContent =
        op === "export"
          ? "已保存至 " + value
          : "已请求打开客户端，请在客户端中确认连接状态。";
      msg.classList.remove("bad");
    } catch (e) {
      msg.classList.add("bad");
      msg.textContent = e.message;
    }
  }
  form.onsubmit = (e) => {
    e.preventDefault();
    launch("desktop");
  };
  download.onclick = () => launch("export");
  if (store) store.onclick = busy(store, () => request({ Op: "client" }));
  return {
    credentials,
    show() {},
    snapshot() {
      return {
        Kind: f.Kind.value,
        Host: f.Host.value.trim(),
        Port: +f.Port.value,
        Display: f.Display.value,
        Clipboard: f.Kind.value === "rdp" && f.Clipboard.checked,
      };
    },
  };
}
