import { api, esc, table, date, opt, xlsx, busy } from "./lib.js";
import { icon as I } from "./icons.js";

const count = (n) => n.toLocaleString("en-US");
const base = (k) => k.replace("One", "");
const cards = [
  ["监测目标", "server", "blue", "devices", "targets", "按 IP 或域名去重"],
  ["服务记录", "cable", "ok", "devices", "services", "台账中带端口的记录"],
  [
    "最近成功",
    "circle-check",
    "ok",
    "latest",
    "ok",
    "各 Ping 和端口任务中最近一次成功的目标",
  ],
  [
    "异常 / 未响应",
    "circle-alert",
    "warn",
    "latest",
    "bad",
    "各 Ping 和端口任务中最近一次失败的目标",
  ],
];

export function dashboard(panel, { devices, jobs, jobLabel, pages, preview }) {
  const summary = panel.querySelector("#summary"),
    live = panel.querySelector("#live");
  const titles = Object.keys(jobLabel);
  const targets = new Set(devices.map((d) => d.IP)).size,
    services = devices.reduce((n, d) => n + Number(!!d.Port), 0);
  summary.innerHTML = `<div class="metrics">${cards.map(([label, icon, tone, page, view, hint]) => `<button class="card metric" data-go="${page}" data-view="${view}" title="${hint}"><span class="symbol ${tone}">${I(icon, 21)}</span><span><small>${label}</small><strong class="num"></strong></span>${I("chevron-right", 15)}</button>`).join("")}</div>`;
  const values = summary.querySelectorAll("strong");
  const active = panel.querySelector("#activeCount"),
    idle = panel.querySelector("#idle"),
    recent = panel.querySelector("#lastTasks"),
    notice = panel.querySelector("#taskNotice");
  let background = [],
    closed = false,
    timer,
    failed = false;
  const ctl = new AbortController();
  function draw() {
    if (closed) return;
    let success = 0,
      issues = 0;
    const tasks = [],
      ended = [];
    if (preview) {
      const a = preview.read();
      const action = {
        page: preview.id,
        title: pages[preview.id][0],
        key: "preview",
        target: a?.target || "查看结果",
        detail: a?.detail || "已结束",
        paused: a?.paused,
      };
      if (a) tasks.push(action);
      else ended.push(action);
    }
    for (const k of titles) {
      const j = jobs[k];
      if (!j.Total) continue;
      let ok = 0,
        bad = 0;
      for (const x of j.map.values())
        if (x.N) {
          if (x.Fail) bad++;
          else ok++;
        }
      success += ok;
      issues += bad;
      const single = k !== base(k),
        x = single ? j.map.values().next().value : null;
      const t = {
        key: k,
        page: base(k),
        job: k,
        title: jobLabel[k],
        paused: j.Paused,
        target: single ? x?.Key || "等待响应" : count(j.Total) + " 个目标",
        detail:
          (j.Loop ? "持续 · 第 " + count(j.Round) + " 轮" : "单次") +
          " · " +
          count(j.Done) +
          " / " +
          count(j.Total),
        result: single
          ? x?.Status
          : "成功 " + count(ok) + " · 异常 " + count(bad),
        bad,
        done: j.Done,
        total: j.Total,
      };
      if (j.Running) tasks.push(t);
      else ended.push(t);
    }
    for (const a of background) {
      const title =
        a.Title ||
        (a.Kind
          ? a.Kind + " 服务"
          : a.Page === "speed"
            ? "内网测速接收端"
            : "链路监控");
      tasks.push({
        key: a.Focus || a.Kind || a.Page,
        page: a.Page,
        focus: a.Focus || a.Kind || (a.Page === "speed" ? "receiver" : ""),
        title,
        target: a.Target,
        detail: a.Detail,
      });
    }
    [targets, services, success, issues].forEach(
      (v, i) => (values[i].textContent = count(v)),
    );
    const paused = tasks.filter((t) => t.paused).length;
    active.textContent =
      `${tasks.length - paused} 项运行中` +
      (paused ? " · " + paused + " 项已暂停" : "");
    const note = [
      failed ? "后台服务状态暂时无法读取，正在重试。" : "",
      tasks.some((t) => t.key === "preview")
        ? "返回" +
          pages[preview.id][0] +
          "可继续查看，打开其他功能将结束该页面任务。"
        : "",
    ].join("");
    notice.textContent = note;
    notice.hidden = !note;
    idle.hidden = !!tasks.length;
    panel.classList.toggle("has-tasks", tasks.length > 0);
    // Keep the actual buttons stable across refreshes for mouse and keyboard users.
    const keep = new Set(tasks.map((t) => t.key));
    for (const b of [...live.children])
      if (!keep.has(b.dataset.task)) b.remove();
    tasks.forEach((t, i) => {
      let b = live.querySelector(`[data-task="${t.key}"]`);
      if (!b) {
        b = document.createElement("button");
        b.className = "running-task";
        b.dataset.task = t.key;
        b.dataset.go = t.page;
        if (t.job) b.dataset.job = t.job;
        if (t.focus) b.dataset.focus = t.focus;
        b.innerHTML = `<span class="symbol blue">${I(pages[t.page][1], 19)}</span><span class="task-main"><b>${esc(t.title)}</b><small></small></span><span class="task-step"><span></span>${t.total ? "<progress></progress>" : ""}</span><span class="task-result"></span><span class="badge"></span>${I("chevron-right", 16)}`;
      }
      if (live.children[i] !== b)
        live.insertBefore(b, live.children[i] || null);
      b.querySelector("small").textContent = t.target;
      b.querySelector(".task-step span").textContent = t.detail;
      b.querySelector(".task-result").textContent = t.result || "";
      b.querySelector(".task-result").classList.toggle("has-error", !!t.bad);
      const badge = b.querySelector(".badge");
      badge.className = "badge " + (t.paused ? "warn" : "ok");
      badge.textContent = t.paused ? "已暂停" : "运行中";
      if (t.total) {
        const p = b.querySelector("progress");
        p.max = t.total;
        p.value = t.done;
      }
    });
    const html = ended
      .map(
        (t) =>
          `<button data-go="${t.page}" ${t.job ? `data-job="${t.job}"` : ""}>${I(pages[t.page][1], 15)}${esc(t.title)} · ${esc(t.result || t.detail)} ${I("chevron-right", 14)}</button>`,
      )
      .join("");
    if (recent.dataset.last !== html) {
      recent.dataset.last = html;
      recent.innerHTML = html ? "<small>已结束</small>" + html : "";
      recent.hidden = !html;
    }
  }
  async function poll() {
    try {
      const reply = await api("/workbench", {}, ctl.signal);
      background = reply.Active || [];
      failed = false;
    } catch {
      failed = true;
    }
    if (closed) return;
    draw();
    timer = setTimeout(poll, 1500);
  }
  draw();
  poll();
  return {
    draw,
    close() {
      closed = true;
      clearTimeout(timer);
      ctl.abort();
    },
  };
}

// Mirror the workbench counts: one latest observation per task and target key.
export function latest(el, { jobs, jobLabel, view, pager, paged }) {
  el.innerHTML = `<div class="card pad0"><div class="row inset"><select id="lastStatus" aria-label="最新状态">${opt("ok", "最近成功") + opt("bad", "异常 / 未响应") + opt("all", "全部结果")}</select><select id="lastKind" aria-label="测试任务">${
    opt("", "全部任务") +
    Object.entries(jobLabel)
      .map(([k, v]) => opt(k, v))
      .join("")
  }</select><input id="lastQuery" type="search" class="grow" placeholder="搜索名称、IP、域名或端口"><button id="lastExport">${I("download")} 导出 Excel</button></div><div id="lastResults"></div></div><p class="note">显示本次打开应用后，各项 Ping 和端口测试中每个目标的最新结果。未完成首次检查的目标不计入。点击目标可打开对应测试，完整记录可在「历史记录」查询。</p>`;
  const get = (s) => el.querySelector(s);
  const status = get("#lastStatus"),
    kind = get("#lastKind"),
    query = get("#lastQuery"),
    box = get("#lastResults"),
    save = get("#lastExport");
  status.value = view === "bad" ? "bad" : "ok";
  let page = 0;
  const cols = [
    "目标 / 协议",
    "任务",
    "设备名称",
    "最新状态",
    "实际 IPv4",
    "耗时 ms",
    "检查时间",
  ];
  const fields = ([k, x]) => [
    x.Key,
    jobLabel[k],
    x.Name || "—",
    x.Status,
    x.Resolved || "—",
    x.Fail ? "—" : x.MS.toFixed(2),
    date(x.T),
  ];
  let rows = [];
  function draw(n = page) {
    const q = query.value.trim().toLowerCase();
    rows = [];
    for (const [k, j] of Object.entries(jobs)) {
      if (kind.value && kind.value !== k) continue;
      for (const x of j.map.values()) {
        if (
          !x.N ||
          (status.value === "ok" && x.Fail) ||
          (status.value === "bad" && !x.Fail)
        )
          continue;
        if (
          q &&
          ![x.Key, x.Name, x.Resolved].join(" ").toLowerCase().includes(q)
        )
          continue;
        rows.push([k, x]);
      }
    }
    page = Math.min(n, Math.max(0, Math.ceil(rows.length / 100) - 1));
    const old = box.querySelector(".tablewrap");
    const body = rows
      .slice(page * 100, page * 100 + 100)
      .map((pair) => {
        const [k, x] = pair,
          values = fields(pair);
        return `<tr><td><button class="text result-target" data-go="${base(k)}" data-job="${k}" data-target="${esc(x.Key)}">${esc(x.Key)} ${I("arrow-right", 14)}</button></td><td>${esc(values[1])}</td><td>${esc(values[2])}</td><td><span class="badge ${x.Fail ? "warn" : "ok"}">${esc(x.Status)}</span></td>${values
          .slice(4)
          .map((s) => "<td>" + esc(s) + "</td>")
          .join("")}</tr>`;
      })
      .join("");
    const content =
      table(cols, body, "暂无符合条件的测试结果") +
      pager(rows.length, page, 100);
    if (box.lastContent !== content) {
      box.lastContent = content;
      const focused = box.contains(document.activeElement)
        ? document.activeElement
        : null;
      box.innerHTML = content;
      paged(rows.length, page, 100, (i) => draw(i));
      if (focused) {
        const match = focused.id
          ? get("#" + focused.id)
          : [...box.querySelectorAll(".result-target")].find(
              (b) =>
                b.dataset.target === focused.dataset.target &&
                b.dataset.job === focused.dataset.job,
            );
        match?.focus({ preventScroll: true });
      }
      if (old && old.dataset.page === String(page))
        box.querySelector(".tablewrap").scrollTo(old.scrollLeft, old.scrollTop);
      box.querySelector(".tablewrap").dataset.page = page;
    }
    save.disabled = !rows.length;
  }
  query.oninput = status.onchange = kind.onchange = () => draw(0);
  save.onclick = busy(save, () =>
    xlsx([cols, ...rows.map(fields)], "最新测试结果"),
  );
  draw();
  return () => draw();
}
