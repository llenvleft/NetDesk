import { api, esc, date, toast } from "./lib.js";
import { icon as I } from "./icons.js";

function size(n) {
  const i = Math.max(0, Math.min(3, Math.floor(Math.log2(n || 1) / 10)));
  return (
    (n / 1024 ** i).toFixed(i ? 1 : 0) + " " + ["B", "KiB", "MiB", "GiB"][i]
  );
}
export function sshFiles(box, current) {
  const consoleBox = box.querySelector(".rc-console");
  const button = box.querySelector(".rc-files");
  const dialog = document.createElement("dialog");
  dialog.className = "sf-dialog";
  dialog.innerHTML = `<div class="stack">
 <div class="row"><h2>文件传输</h2><span class="badge ok">SFTP</span><span class="grow"></span><button class="sf-close">关闭</button></div>
 <b class="sf-host"></b>
 <form class="row"><button type="button" class="sf-back">上一级</button><input class="grow" aria-label="远端目录" spellcheck="false" placeholder="远端路径，点号为登录目录"><button>前往</button><button type="button" class="sf-refresh">刷新</button></form>
 <div class="sf-list tablewrap"></div>
 <div class="sf-drop"><div class="row"><button class="sf-pick">选择文件</button><input type="file" multiple hidden><span class="grow sf-selection"></span><button class="sf-remove" hidden>移除首个</button><button class="primary sf-send">上传到此目录</button></div><small class="sf-dest"></small></div>
 <div class="row"><span class="sf-note grow" role="status"></span><button class="sf-stop" hidden>取消传输</button></div>
 <progress hidden></progress>
 <small>下载到本机 Downloads / NetDesk / SFTP，重名自动编号。上传不覆盖同名文件。每个文件最大 8 GiB。</small></div>`;
  box.append(dialog);
  const get = (s) => dialog.querySelector(s),
    list = get(".sf-list"),
    note = get(".sf-note"),
    input = get("form input"),
    pick = get('input[type="file"]'),
    progress = get("progress");
  let session = null,
    dir = "",
    parent = "",
    selected = [],
    task = null;
  function valid() {
    return session?.id && current() === session && !session.ctl.signal.aborted;
  }
  function sync() {
    for (const b of dialog.querySelectorAll("button,input"))
      b.disabled = !!task;
    get(".sf-stop").hidden = !task;
    get(".sf-stop").disabled = false;
    get(".sf-remove").hidden = !selected.length;
    get(".sf-remove").title = selected[0]?.name || "";
    get(".sf-remove").textContent = selected.length > 1 ? "移除首个" : "移除";
    get(".sf-send").disabled = !!task || !selected.length || !dir;
    get(".sf-back").disabled = !!task || !parent || dir === parent;
    get(".sf-selection").textContent = selected.length
      ? selected.map((f) => f.name).join("、") +
        " · " +
        size(selected.reduce((a, f) => a + f.size, 0))
      : "也可拖入本地文件";
    get(".sf-dest").textContent = dir
      ? "上传目标　" + session.target + "  →  " + dir
      : "请先读取远端目录";
  }
  function message(text, error = false) {
    note.textContent = text;
    note.classList.toggle("sf-error", error);
  }
  async function call(Op, args = {}, file) {
    const data = { Op, ID: session.id, ...args };
    const signal = task.signal;
    return api(
      "/ssh-files",
      new Blob([JSON.stringify(data) + "\n", ...(file ? [file] : [])]),
      signal,
    );
  }
  async function run(fn) {
    if (!valid() || task) return;
    const ctl = (task = new AbortController());
    sync();
    const abort = () => ctl.abort();
    const signal = session.ctl.signal;
    signal.addEventListener("abort", abort, { once: true });
    try {
      await fn();
    } catch (e) {
      if (task === ctl)
        message(
          ctl.signal.aborted ? "已取消，请刷新核对远端文件。" : e.message,
          true,
        );
    } finally {
      signal.removeEventListener("abort", abort);
      if (task === ctl) {
        task = null;
        progress.hidden = true;
        sync();
      }
    }
  }
  async function browse(path, success = "") {
    message("正在读取远端目录…");
    const data = await call("list", { Dir: path || "." });
    if (!valid()) return;
    input.value = dir = data.Dir;
    parent = data.Parent;
    const items = data.Items;
    list.innerHTML = `<table><thead><tr><th>远端文件</th><th>大小</th><th>修改时间</th><th>操作</th></tr></thead><tbody>${items.map((v, i) => `<tr><td>${v.Dir ? I("folder", 15) : ""} ${esc(v.Name)}</td><td>${v.Dir ? "—" : size(v.Size)}</td><td>${date(v.Time)}</td><td><button data-index="${i}">${v.Dir ? "打开" : "下载"}</button></td></tr>`).join("") || '<tr><td colspan="4" class="empty">目录中没有可显示的文件</td></tr>'}</tbody></table>`;
    list.scrollTop = 0;
    list.onclick = (e) => {
      const b = e.target.closest("button[data-index]");
      if (!b || task) return;
      if (input.value !== dir)
        return message(
          "目录已修改，请先点击「前往」或「刷新」核对当前目录。",
          true,
        );
      const v = items[+b.dataset.index];
      if (v.Dir) run(() => browse(dir.replace(/\/$/, "") + "/" + v.Name));
      else
        run(async () => {
          const saved = await transfer("download", v);
          message("下载完成 · " + saved);
        });
    };
    message(success || `${items.length} 项 · 仅显示目录和普通文件`);
  }
  async function transfer(op, item, file) {
    if (item.Size > 8 * 1024 ** 3) throw Error("单个文件不能超过 8 GiB");
    const ctl = task;
    const label = (file ? "正在上传 " : "正在下载 ") + item.Name;
    message(label);
    progress.max = item.Size || 1;
    progress.value = 0;
    progress.hidden = false;
    let timer;
    async function tick() {
      try {
        const n = await call("progress");
        if (ctl !== task || ctl.signal.aborted || finished) return;
        progress.value = n;
        message(label + " · " + size(n) + " / " + size(item.Size));
        timer = setTimeout(tick, 400);
      } catch {}
    }
    let finished = false;
    timer = setTimeout(tick, 300);
    try {
      return await call(
        op,
        { Dir: dir, Name: item.Name, Size: item.Size },
        file,
      );
    } finally {
      finished = true;
      clearTimeout(timer);
    }
  }
  function choose(files) {
    if (task || !files.length) return;
    selected = [...files];
    sync();
  }
  function open(files = []) {
    if (!current()?.id) return toast("请先连接 SSH，再拖入文件");
    if (dialog.open) {
      choose(files);
      return;
    }
    if (current() !== session) {
      dir = parent = input.value = "";
      list.replaceChildren();
      session = current();
    }
    selected = [...files];
    get(".sf-host").textContent = "远端主机　" + session.target;
    dialog.showModal();
    run(() => browse(dir || "."));
  }
  button.onclick = () => open();
  get("form").onsubmit = (e) => {
    e.preventDefault();
    run(() => browse(input.value));
  };
  get(".sf-back").onclick = () => run(() => browse(parent));
  get(".sf-refresh").onclick = () => run(() => browse(dir || "."));
  get(".sf-pick").onclick = () => pick.click();
  pick.onchange = () => {
    choose(pick.files);
    pick.value = "";
  };
  get(".sf-remove").onclick = () => {
    selected.shift();
    sync();
    message(selected.length ? "请核对剩余文件和上传目标" : "已清空待上传文件");
  };
  get(".sf-send").onclick = () =>
    run(async () => {
      if (input.value !== dir)
        throw Error("目录已修改，请先点击「前往」核对上传位置");
      const count = selected.length;
      while (selected.length) {
        const file = selected[0];
        try {
          await transfer("upload", { Name: file.name, Size: file.size }, file);
        } catch (e) {
          throw Error(
            file.name +
              " · " +
              e.message +
              "。已传 " +
              (count - selected.length) +
              " 个，可移除当前文件后继续。",
          );
        }
        selected.shift();
        sync();
      }
      await browse(dir, "上传完成 · " + count + " 个文件");
    });
  get(".sf-stop").onclick = () => task?.abort();
  get(".sf-close").onclick = () => dialog.close();
  dialog.oncancel = (e) => {
    if (task) e.preventDefault();
  };
  dialog.onclose = () => {
    if (dialog.open) return;
    selected = [];
    pick.value = "";
    if (valid()) box.querySelector(".xterm-helper-textarea")?.focus();
  };
  for (const area of [consoleBox, dialog]) {
    area.addEventListener(
      "dragover",
      (e) => {
        if (!Array.from(e.dataTransfer.types).includes("Files")) return;
        e.preventDefault();
        e.stopPropagation();
        e.dataTransfer.dropEffect = task ? "none" : "copy";
        area.classList.add("sf-hover");
      },
      true,
    );
    area.addEventListener("dragleave", (e) => {
      if (!area.contains(e.relatedTarget)) area.classList.remove("sf-hover");
    });
    area.addEventListener(
      "drop",
      (e) => {
        e.preventDefault();
        e.stopPropagation();
        area.classList.remove("sf-hover");
        if (
          [...e.dataTransfer.items].some(
            (i) => i.webkitGetAsEntry?.()?.isDirectory,
          )
        )
          return toast("请选择普通文件，暂不支持整个目录");
        if (e.dataTransfer.files.length) open(e.dataTransfer.files);
      },
      true,
    );
  }
  return (connected) => {
    button.disabled = !connected;
    if (!connected) {
      task?.abort();
      dialog.close();
      session = null;
      dir = parent = "";
      list.replaceChildren();
    }
  };
}
