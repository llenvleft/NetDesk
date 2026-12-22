import { api, esc, opt, field, toast } from "./lib.js";
import { icon as I } from "./icons.js";

const id = () =>
  Array.from(crypto.getRandomValues(new Uint32Array(4)), (v) =>
    v.toString(16).padStart(8, "0"),
  ).join("");
const labels = {
  ssh: "SSH",
  serial: "串口",
  telnet: "Telnet",
  rdp: "RDP",
  vnc: "VNC",
};
const ports = { ssh: 22, telnet: 23, rdp: 3389, vnc: 5900 };
const target = (p) =>
  p.Kind === "serial"
    ? (p.Device || "待选择串口") + " · " + p.Baud
    : p.Host + ":" + p.Port;
// Passwords belong to a specific endpoint and account, never to a folder or label.
export function sameDestination(a, b) {
  return (
    !!a &&
    !!b &&
    a.Kind === b.Kind &&
    (a.Kind === "serial"
      ? !!a.Device && a.Device === b.Device
      : a.Host?.trim() === b.Host?.trim() &&
        +a.Port === +b.Port &&
        (a.Auth || "") === (b.Auth || ""))
  );
}
const drop = (name, options) => `<select name="${name}">${options}</select>`;
const labelField = (name, max = 256) =>
  field(
    "名称",
    `<input autocomplete="off" maxlength="${max}" name="Label" value="${esc(name)}" placeholder="填写便于识别的名称" required>`,
  );
const link = (attr, icon, title) =>
  `<button type="button" class="rb-icon" ${attr} title="${title}" aria-label="${title}">${I(icon, 16)}</button>`;
const tidy = (text, max) =>
  Array.from((text || "").replace(/[\x00-\x1f\x7f-\x9f]/g, " ").trim())
    .slice(0, max)
    .join("");

// A profile describes how to open one tab. It never contains a live session,
// typed input, passwords, key paths, terminal output or accepted host keys.
export function terminalLibrary(root, info, { open, active, updated }) {
  const side = root.querySelector(".rb-side");
  side.innerHTML = `<div class="row between rb-title"><b>终端库</b>${link("data-new-folder", "plus", "新建分组")}</div>
 <input type="search" class="rb-filter" placeholder="搜索名称、地址或协议" aria-label="搜索终端">
 <div class="rb-tree"></div><div class="rb-summary"></div><div class="rb-list"></div>
 <button class="text rb-import">${I("database", 16)} 从设备台账导入</button>`;
  const $ = (s) => side.querySelector(s),
    tree = $(".rb-tree"),
    list = $(".rb-list"),
    search = $(".rb-filter"),
    save = root.querySelector(".rc-save"),
    modal = document.createElement("dialog");
  modal.className = "rb-modal";
  root.append(modal);
  let data,
    folder = "*",
    groupIndex,
    paths,
    children,
    offset = 0,
    storing = false;
  const folded = new Set();
  const ready = api("/remote-library", { Op: "list" })
    .then((value) => {
      data = value;
      index();
      draw();
      return true;
    })
    .catch((err) => {
      list.textContent = err.message;
      return false;
    });
  function index() {
    groupIndex = new Map(data.Groups.map((g) => [g.ID, g]));
    paths = new Map([["", ""]]);
    children = new Map();
    for (const g of data.Groups) {
      if (!children.has(g.Parent)) children.set(g.Parent, []);
      children.get(g.Parent).push(g);
    }
    function path(key) {
      if (!paths.has(key)) {
        const g = groupIndex.get(key),
          parent = path(g.Parent);
        paths.set(key, (parent ? parent + " / " : "") + g.Name);
      }
      return paths.get(key);
    }
    for (const g of data.Groups) path(g.ID);
  }
  function parentOf(key) {
    return groupIndex.get(key)?.Parent || "";
  }
  function under(key, parent) {
    while (key) {
      if (key === parent) return true;
      key = parentOf(key);
    }
    return false;
  }
  function groupOptions(exclude = "", top = "未分组") {
    return (
      opt("", top) +
      data.Groups.filter((g) => !exclude || !under(g.ID, exclude))
        .map((g) => opt(g.ID, paths.get(g.ID)))
        .join("")
    );
  }
  function reveal(key) {
    folder = key;
    while (key) {
      folded.delete(key);
      key = parentOf(key);
    }
    offset = 0;
    search.value = "";
    draw();
  }
  function draw() {
    if (!data) return;
    const counts = new Map();
    for (const p of data.Profiles) {
      let k = p.Group;
      do {
        counts.set(k, (counts.get(k) || 0) + 1);
        k = parentOf(k);
      } while (k);
    }
    const row = (key, name, count, depth = 0) => {
      const has = children.has(key) && key !== "";
      return `<div class="rb-folder ${folder === key ? "picked" : ""}" style="padding-left:${Math.min(8, depth) * 12}px">
   ${has ? link('data-fold="' + key + '"', folded.has(key) ? "chevron-right" : "chevron-down", folded.has(key) ? "展开" : "折叠") : I(key === "*" ? "database" : "folder-open", 14)}
   <button data-folder="${key}" title="${esc(paths.get(key) || name)}"><span>${esc(name)}</span><small>${count}</small></button>
   ${key && key !== "*" ? link('data-branch="' + key + '"', "settings-2", "编辑分组") : ""}</div>`;
    };
    function branch(parent, depth) {
      return (children.get(parent) || [])
        .map(
          (g) =>
            row(g.ID, g.Name, counts.get(g.ID) || 0, depth) +
            (folded.has(g.ID) ? "" : branch(g.ID, depth + 1)),
        )
        .join("");
    }
    tree.innerHTML =
      row("*", "全部终端", data.Profiles.length) +
      row("", "未分组", counts.get("") || 0) +
      branch("", 0);
    display();
  }
  function display() {
    if (!data) return;
    const term = search.value.trim().toLowerCase();
    const rows = data.Profiles.filter(
      (p) =>
        (folder === "*" ||
          p.Group === folder ||
          (folder && under(p.Group, folder))) &&
        (!term ||
          [p.Name, target(p), p.Kind, labels[p.Kind], paths.get(p.Group)]
            .join(" ")
            .toLowerCase()
            .includes(term)),
    );
    const num = 80;
    offset = Math.min(
      offset,
      Math.max(0, Math.floor((rows.length - 1) / num) * num),
    );
    $(".rb-summary").innerHTML =
      `<span class="grow">${rows.length} 个终端</span>${rows.length > num ? link("data-prev", "chevron-left", "上一页") + Math.floor(offset / num + 1) + "/" + Math.ceil(rows.length / num) + link("data-next", "chevron-right", "下一页") : ""}`;
    list.innerHTML =
      rows
        .slice(offset, offset + num)
        .map(
          (p) => `<div class="rb-item" data-id="${p.ID}">
    <button class="rb-open" title="${esc((paths.get(p.Group) || "未分组") + " / " + p.Name + " · " + target(p))}">
    <strong>${esc(p.Name)}</strong><small><b>${labels[p.Kind]}</b> ${esc(target(p))}</small></button>
    ${link("data-another", "plus", "另开会话")}${link("data-manage", "settings-2", "编辑终端")}</div>`,
        )
        .join("") ||
      `<div class="rb-empty">${term ? "没有匹配的终端" : "暂无终端<br>保存当前配置或从台账导入"}</div>`;
    mark();
    list.scrollTop = 0;
  }
  function mark() {
    for (const item of list.children)
      item.classList.toggle(
        "picked",
        !!item.dataset.id && item.dataset.id === active()?.profileID,
      );
  }
  function editor(title, content, submit, ok = "保存", remove) {
    if (modal.open) return;
    modal.innerHTML = `<form class="stack"><div class="row between"><h2>${title}</h2>${link("data-cancel", "x", "关闭")}</div>${content}
  <div class="rc-err" role="alert"></div>
  <div class="row">${remove ? '<button type="button" class="danger" data-remove>删除</button>' : ""}<span class="grow"></span><button type="button" data-cancel>取消</button><button type="submit" class="primary">${ok}</button></div></form>`;
    const form = modal.querySelector("form"),
      f = form.elements;
    const run = async (fn) => {
      if (storing) return;
      storing = true;
      const err = form.querySelector(".rc-err");
      err.textContent = "";
      form.inert = true;
      try {
        if ((await fn(f)) !== false) modal.close();
      } catch (e) {
        err.textContent = e.message;
      } finally {
        storing = false;
        form.inert = false;
      }
    };
    modal.oncancel = (e) => {
      if (storing) e.preventDefault();
    };
    form.onsubmit = (e) => {
      e.preventDefault();
      run(submit);
    };
    if (remove) form.querySelector("[data-remove]").onclick = () => run(remove);
    for (const btn of form.querySelectorAll("[data-cancel]"))
      btn.onclick = () => modal.close();
    modal.onclose = () => {
      if (f.Secret) f.Secret.value = "";
    };
    modal.showModal();
    f.Label?.select();
    return f;
  }
  async function store(next, key, message, Credential) {
    const revision = await api("/remote-library", {
      Op: "save",
      Library: next,
      Credential,
    });
    data = { ...next, Revision: revision };
    index();
    reveal(key);
    updated(data.Profiles);
    if (message) toast(message);
  }
  function groupDialog(g) {
    const f = editor(
      g ? "编辑分组" : "新建分组",
      labelField(g?.Name || "", 128) +
        field("上级分组", drop("Parent", groupOptions(g?.ID, "顶层分组"))) +
        "<small>可将整个分组移到另一组下，已有终端和下级分组一起移动。</small>",
      async (f) => {
        const next = {
          ID: g?.ID || id(),
          Name: f.Label.value.trim(),
          Parent: f.Parent.value,
        };
        await store(
          {
            ...data,
            Groups: g
              ? data.Groups.map((x) => (x.ID === g.ID ? next : x))
              : [...data.Groups, next],
          },
          next.ID,
        );
      },
      "保存",
      g &&
        (async () => {
          if (
            !confirm(
              "删除分组「" + g.Name + "」？组内终端和下级分组将移至上一级。",
            )
          )
            return false;
          const Groups = data.Groups.filter((x) => x.ID !== g.ID).map((x) =>
            x.Parent === g.ID ? { ...x, Parent: g.Parent } : x,
          );
          const Profiles = data.Profiles.map((x) =>
            x.Group === g.ID ? { ...x, Group: g.Parent } : x,
          );
          await store({ ...data, Groups, Profiles }, g.Parent || "*");
        }),
    );
    if (f) f.Parent.value = g ? g.Parent : folder === "*" ? "" : folder;
  }
  function profileDialog(item, record) {
    const old = record || data.Profiles.find((p) => p.ID === item.profileID);
    const config = item ? item.panel.snapshot() : old;
    const allowPassword = config.Kind !== "ssh" || config.Auth === "password";
    const account = (config.Kind === "ssh" ? config.User : old?.User) || "";
    const canKeep = (fields) =>
      old?.Saved &&
      !fields.Copy?.checked &&
      sameDestination(old, config) &&
      fields.Account.value.trim() === (old.User || "");
    const initial =
      item?.name || old?.Name || config.Host || config.Device || "";
    const f = editor(
      record ? "编辑终端" : "保存终端",
      `<div class="rb-endpoint">${labels[config.Kind]} · ${esc(config.Host || config.Kind === "serial" ? target(config) : "尚未填写主机地址")}</div>` +
        labelField(initial) +
        field("所属分组", drop("Group", groupOptions())) +
        `<div class="rb-login">
           ${field(config.Kind === "ssh" ? "登录账号" : "登录账号（可选）", `<input name="Account" maxlength="128" autocomplete="off" spellcheck="false" value="${esc(account)}" placeholder="用户名或域名\\用户名">`)}
           ${
             allowPassword
               ? `<label><input name="Remember" type="checkbox"> 保存密码到本机</label>
             <div class="rb-secret" hidden>${field("登录密码", '<input type="password" name="Secret" autocomplete="new-password" maxlength="2048">')}</div>`
               : "<small>私钥和私钥口令不会保存。</small>"
           }
           <small class="rb-security"></small>
         </div>` +
        (item && old
          ? '<label><input name="Copy" type="checkbox"> 另存为新终端</label>'
          : ""),
      async (f) => {
        const profile = {
          ...config,
          User: f.Account.value.trim(),
          ID: f.Copy?.checked || !old ? id() : old.ID,
          Name: f.Label.value.trim(),
          Group: f.Group.value,
        };
        if (!profile.Host && profile.Kind !== "serial")
          throw Error("请在连接面板填写主机地址后再保存");
        const keep = canKeep(f);
        const remember = !!f.Remember?.checked;
        const secret = remember ? f.Secret.value : "";
        if (remember && !secret && !keep) throw Error("请填写要保存的密码");
        if (remember && profile.Kind === "ssh" && !profile.User)
          throw Error("请填写登录账号");
        if (
          old?.Saved &&
          old.ID === profile.ID &&
          !remember &&
          !confirm("此操作将移除该终端已保存的密码，是否继续？")
        )
          return false;
        profile.Saved = remember;
        const credential = secret
          ? { ID: profile.ID, Password: secret }
          : !remember && old?.Saved && old.ID === profile.ID
            ? { ID: profile.ID, Remove: true }
            : undefined;
        const Profiles =
          profile.ID === old?.ID
            ? data.Profiles.map((p) => (p.ID === profile.ID ? profile : p))
            : [profile, ...data.Profiles];
        await store(
          { ...data, Profiles },
          folder === "*" ||
            folder === profile.Group ||
            (folder && under(profile.Group, folder))
            ? folder
            : profile.Group || "*",
          "已保存终端「" + profile.Name + "」",
          credential,
        );
        if (item) {
          item.profileID = profile.ID;
          item.alias = "";
          item.panel.rename?.(profile.Name);
          if (config.Kind === "ssh" && !item.panel.busy()) {
            const user = item.box.querySelector("[name=User]");
            if (secret || user.value.trim() !== profile.User)
              item.box.querySelector("[name=Password]").value = "";
            user.value = profile.User;
          }
          updated(data.Profiles);
          mark();
        }
      },
      "保存",
      record &&
        (async () => {
          if (
            !confirm(
              "从终端库移除「" +
                record.Name +
                "」？" +
                (record.Saved ? "已保存的密码也会移除。" : "") +
                "已打开的会话将保持连接。",
            )
          )
            return false;
          await store(
            {
              ...data,
              Profiles: data.Profiles.filter((p) => p.ID !== record.ID),
            },
            folder,
          );
        }),
    );
    if (!f) return;
    f.Group.value = old?.Group ?? (folder === "*" ? "" : folder);
    const security = modal.querySelector(".rb-security");
    const hint =
      info.OS === "darwin"
        ? "通过 macOS 钥匙串保护。"
        : "通过 Windows 当前用户的 DPAPI 保护。";
    function syncLogin() {
      const keep = canKeep(f);
      if (!allowPassword) return;
      const remember = f.Remember.checked;
      modal.querySelector(".rb-secret").hidden = !remember;
      f.Secret.required = remember && !keep;
      f.Secret.placeholder = keep ? "已保存，留空不更改" : "请输入密码";
      if (!remember) f.Secret.value = "";
      security.textContent = remember
        ? hint +
          (keep ? "取消勾选并保存可移除密码。" : "仅用于当前设备和账号。")
        : old?.Saved && !f.Copy?.checked
          ? "保存后将移除原密码。"
          : "仅保存连接参数和账号，不保存密码。";
    }
    if (allowPassword && config.Kind === "serial" && !config.Device) {
      f.Remember.disabled = true;
      security.textContent = "选择实际串口后才能保存密码。";
    } else if (allowPassword) {
      f.Remember.checked = !!canKeep(f);
      f.Remember.onchange = () => {
        if (
          f.Remember.checked &&
          !f.Copy?.checked &&
          item &&
          config.Kind === "ssh" &&
          f.Account.value.trim() === account
        )
          f.Secret.value = item.box.querySelector("[name=Password]").value;
        syncLogin();
        if (f.Remember.checked && !f.Secret.value) f.Secret.focus();
      };
      f.Account.oninput = () => {
        f.Secret.value = "";
        if (old?.Saved) f.Remember.checked = !!canKeep(f);
        syncLogin();
      };
      if (f.Copy)
        f.Copy.onchange = () => {
          f.Secret.value = "";
          f.Remember.checked = !!canKeep(f);
          syncLogin();
        };
      syncLogin();
    }
    if (item?.panel.busy?.() && config.Kind === "ssh")
      f.Account.readOnly = true;
  }
  function importer(rows, preselect) {
    if (!rows.length) {
      toast("暂无设备，请先在设备台账导入或勾选设备");
      return;
    }
    const f = editor(
      "从设备台账导入终端",
      `<div class="rb-fields">${field(
        "连接方式",
        drop(
          "Mode",
          opt("auto", "按端口识别") +
            Object.entries(labels)
              .filter(([k]) => k !== "vnc" || info.OS === "darwin")
              .map(([k, v]) => opt(k, v))
              .join(""),
        ),
      )}
   ${field("导入到", drop("To", groupOptions("", "顶层")))}
   ${field("端口策略", drop("PortMode", opt("ledger", "优先使用台账 TCP 端口") + opt("standard", "使用协议默认端口")))}
   ${field("筛选台账分组", drop("Source", opt("", "全部分组") + [...new Set(rows.map((x) => x.Group).filter(Boolean))].map((n) => opt(n)).join("")))}</div>
   <label><input type="checkbox" name="Keep" checked> 保留台账分组（按 / 分层）</label>
   <small class="rb-rule"></small>
   <div class="row"><input type="search" name="Query" placeholder="筛选名称、IP 或域名" class="grow"><button type="button" data-all>全选筛选结果</button><button type="button" data-none>清空</button></div>
   <div class="rb-preview"></div><div class="row"><b class="rb-total grow"></b><button data-prev type="button">上一页</button><button data-next type="button">下一页</button></div>
   <small>仅写入本机终端库，不会发起连接。相同分组、名称、协议及目标的记录自动去重。</small>`,
      async (f) => {
        if (!chosen.size) throw Error("请至少选择一条记录");
        const Groups = data.Groups.slice(),
          Profiles = data.Profiles.slice();
        const byName = new Map(
          Groups.map((g) => [g.Parent + "|" + g.Name, g.ID]),
        );
        const signature = (p) =>
          JSON.stringify([
            p.Group,
            p.Name,
            p.Kind,
            p.Host || p.Device || "",
            p.Port || 0,
          ]);
        const seen = new Set(Profiles.map(signature));
        for (const i of chosen) {
          const row = rows[i],
            p = build(row);
          p.Group = f.To.value;
          if (f.Keep.checked && row.Group && row.Group !== "未分组") {
            for (const Name of row.Group.split("/")
              .map((v) => tidy(v, 128))
              .filter(Boolean)) {
              const k = p.Group + "|" + Name;
              if (!byName.has(k)) {
                const ID = id();
                Groups.push({ Name, ID, Parent: p.Group });
                byName.set(k, ID);
              }
              p.Group = byName.get(k);
            }
          }
          const sig = signature(p);
          if (!seen.has(sig)) {
            seen.add(sig);
            p.ID = id();
            Profiles.push(p);
          }
        }
        const count = Profiles.length - data.Profiles.length;
        if (!count) throw Error("所选终端均已存在");
        await store(
          { ...data, Groups, Profiles },
          f.To.value || "*",
          "已导入 " +
            count +
            " 个终端，跳过 " +
            (chosen.size - count) +
            " 条重复记录",
        );
        root.classList.remove("rb-hidden");
        toggleState();
      },
      "导入终端",
    );
    if (!f) return;
    f.To.value = folder === "*" ? "" : folder;
    const form = modal.querySelector("form"),
      preview = form.querySelector(".rb-preview");
    const chosen = new Set(preselect ? rows.map((_, i) => i) : []);
    let page = 0,
      indices = [];
    function build(d) {
      const port = d.Proto === "UDP" ? 0 : d.Port;
      const Kind =
        f.Mode.value === "auto"
          ? port === 23
            ? "telnet"
            : port === 3389
              ? "rdp"
              : port === 5900 && info.OS === "darwin"
                ? "vnc"
                : "ssh"
          : f.Mode.value;
      const p = { Kind, Name: tidy(d.Name, 256) || d.IP };
      if (Kind === "serial")
        return {
          ...p,
          Charset: "default",
          EOL: "CR",
          Bits: 8,
          Stops: 1,
          Parity: "none",
          Baud: 9600,
        };
      p.Host = d.IP;
      p.Port = (f.PortMode.value === "ledger" && port) || ports[Kind];
      if (Kind === "ssh") return { ...p, Charset: "default", Auth: "password" };
      if (Kind === "telnet") return { ...p, Charset: "default", EOL: "CRLF" };
      return { ...p, Display: "full" };
    }
    const total = () => {
      form.querySelector(".rb-total").textContent =
        `已选 ${chosen.size} / ${rows.length} 条 · 筛选 ${indices.length} 条 · 第 ${page + 1} / ${Math.max(1, Math.ceil(indices.length / 60))} 页`;
    };
    function render() {
      const serial = f.Mode.value === "serial";
      f.PortMode.disabled = serial;
      form.querySelector(".rb-rule").textContent = serial
        ? "串口只导入设备名称和分组。请在连接时选择实际 Console 线。"
        : "自动识别 23 为 Telnet，3389 为 RDP" +
          (info.OS === "darwin" ? "，5900 为 VNC" : "") +
          "，其他按 SSH 处理。UDP 和空端口使用默认值。";
      preview.innerHTML =
        indices
          .slice(page * 60, page * 60 + 60)
          .map((i) => {
            const d = rows[i],
              p = build(d);
            return `<label><input type="checkbox" data-index="${i}" ${chosen.has(i) ? "checked" : ""}><b>${esc(p.Name)}</b><span>${esc(d.Group)}</span><span>${labels[p.Kind]} · ${esc(target(p))}</span></label>`;
          })
          .join("") || '<p class="empty">没有匹配的设备</p>';
      preview.scrollTop = 0;
      form.querySelector("[data-prev]").disabled = page === 0;
      form.querySelector("[data-next]").disabled =
        (page + 1) * 60 >= indices.length;
      total();
    }
    function filter() {
      page = 0;
      const q = f.Query.value.trim().toLowerCase();
      indices = rows.flatMap((d, i) =>
        (!f.Source.value || d.Group === f.Source.value) &&
        (!q || (d.Name + " " + d.IP).toLowerCase().includes(q))
          ? [i]
          : [],
      );
      render();
    }
    f.Query.oninput = f.Source.onchange = filter;
    f.Mode.onchange = f.PortMode.onchange = render;
    preview.onchange = (e) => {
      const i = Number(e.target.dataset.index);
      if (e.target.checked) chosen.add(i);
      else chosen.delete(i);
      total();
    };
    form.querySelector("[data-all]").onclick = () => {
      chosen.clear();
      indices.forEach((i) => chosen.add(i));
      render();
    };
    form.querySelector("[data-none]").onclick = () => {
      chosen.clear();
      render();
    };
    form.querySelector("[data-prev]").onclick = () => {
      page--;
      render();
    };
    form.querySelector("[data-next]").onclick = () => {
      page++;
      render();
    };
    filter();
  }
  const importRows = async (rows) => {
    if ((await ready) && root.isConnected) importer(rows, true);
  };
  const inventory = async () => {
    const rows = await api("/inventory");
    if ((await ready) && root.isConnected) importer(rows, false);
  };
  $(".rb-import").onclick = inventory;
  save.onclick = async () => {
    if (await ready) profileDialog(active());
  };
  $("[data-new-folder]").onclick = async () => {
    if (await ready) groupDialog();
  };
  search.oninput = () => {
    offset = 0;
    display();
  };
  side.addEventListener("click", (e) => {
    const btn = e.target.closest("button");
    if (!btn || !data) return;
    const a = btn.dataset;
    if ("folder" in a) {
      folder = a.folder;
      offset = 0;
      draw();
    }
    if (a.fold) {
      folded.has(a.fold) ? folded.delete(a.fold) : folded.add(a.fold);
      draw();
    }
    if (a.branch) groupDialog(groupIndex.get(a.branch));
    if ("prev" in a) {
      offset = Math.max(0, offset - 80);
      display();
    }
    if ("next" in a) {
      offset += 80;
      display();
    }
    const row = btn.closest(".rb-item");
    if (row) {
      const p = data.Profiles.find((p) => p.ID === row.dataset.id);
      if ("manage" in a) profileDialog(null, p);
      else {
        open(p, "another" in a);
        mark();
        if (window.innerWidth < 1120) {
          root.classList.add("rb-hidden");
          toggleState();
        }
      }
    }
  });
  const toggle = root.querySelector(".rb-toggle");
  function toggleState() {
    toggle.setAttribute(
      "aria-pressed",
      String(!root.classList.contains("rb-hidden")),
    );
  }
  toggle.onclick = () => {
    root.classList.toggle("rb-hidden");
    toggleState();
  };
  root.classList.toggle("rb-hidden", window.innerWidth < 1120);
  toggleState();
  return { mark, importRows };
}
