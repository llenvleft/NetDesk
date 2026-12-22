import { toast } from "./lib.js";

// Bind to this panel only. A delayed clipboard read must never follow the
// active tab or write into a newly reconnected session.
export function terminalClipboard(box, term, current) {
  const screen = box.querySelector(".rc-screen");
  const copy = box.querySelector(".rc-copy");
  const paste = box.querySelector(".rc-paste");
  const active = (session) =>
    session?.id &&
    current() === session &&
    !session.ctl.signal.aborted &&
    screen.isConnected &&
    screen.getClientRects().length &&
    !term.options.disableStdin;

  for (const button of [copy, paste])
    button.onmousedown = (event) => event.preventDefault();

  term.onSelectionChange(() => {
    copy.disabled = !term.hasSelection();
  });
  async function copySelection() {
    const text = term.getSelection();
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      // WKWebView may only permit the system copy command.
      if (text !== term.getSelection() || !document.execCommand("copy")) {
        toast("请使用系统的复制快捷键。");
        return;
      }
    }
    toast("已复制选中的终端文本");
  }

  function insert(text, session) {
    if (!active(session)) return;
    if (!text) return toast("剪贴板中没有文本");
    if (/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f-\x9f]/.test(text))
      return toast("粘贴内容含终端控制字符，请先清理后重试。");
    if (new TextEncoder().encode(text).length > 65536)
      return toast("一次最多粘贴 64 KiB，请分段粘贴。");
    if (/[\r\n]/.test(text)) {
      const count = text.split(/\r\n?|\n/).length;
      if (
        !confirm(
          `即将向 ${session.target} 粘贴 ${count} 行文本。换行可能直接执行命令，确认继续？`,
        )
      )
        return;
    }
    if (active(session)) {
      term.focus();
      term.paste(text);
    }
  }

  async function readClipboard() {
    const session = current();
    if (!active(session)) return;
    let text;
    try {
      text = await navigator.clipboard.readText();
    } catch {
      if (active(session)) {
        term.focus();
        toast("未获剪贴板读取权限，请在终端使用 ⌘V 或 Ctrl+V。");
      }
      return;
    }
    insert(text, session);
  }
  copy.onclick = copySelection;
  paste.onclick = readClipboard;
  screen.addEventListener(
    "paste",
    (event) => {
      event.preventDefault();
      event.stopImmediatePropagation();
      insert(event.clipboardData?.getData("text/plain"), current());
    },
    true,
  );
  screen.addEventListener(
    "copy",
    (event) => {
      if (!term.hasSelection() || !event.clipboardData) return;
      event.preventDefault();
      event.stopImmediatePropagation();
      event.clipboardData.setData("text/plain", term.getSelection());
    },
    true,
  );
  term.attachCustomKeyEventHandler((e) => {
    if (e.altKey || (!e.ctrlKey && !e.metaKey)) return true;
    const key = e.key.toLowerCase();
    const copying =
      key === "c" && (term.hasSelection() || e.shiftKey || e.metaKey);
    if (!copying && key !== "v") return true;
    if (e.ctrlKey && e.shiftKey) {
      e.preventDefault();
      if (e.type === "keydown" && !e.repeat)
        copying ? copySelection() : readClipboard();
    }
    // Keep the browser's native copy/paste events. With no selection Ctrl+C
    // still passes through xterm as an interrupt.
    return false;
  });
}
