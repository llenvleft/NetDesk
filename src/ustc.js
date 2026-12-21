// Observe the published LibreSpeed result. The university page owns the test.
(() => {
  if (
    window !== top ||
    location.origin !== "https://test.ustc.edu.cn" ||
    location.pathname !== "/"
  )
    return;
  const live = typeof netdeskLive !== "undefined" && netdeskLive;
  let last = "",
    lastIP = "";
  const send = (raw) => {
    if (window.webkit?.messageHandlers?.ustc)
      window.webkit.messageHandlers.ustc.postMessage(raw);
    else window.chrome.webview.postMessage(raw);
  };
  const watch = setInterval(() => {
    const data = window.uiData;
    if (!data) return;
    const ip = String(data.clientIp || "")
      .trim()
      .split(/\s+/)[0];
    if (live && ip !== lastIP && /^[a-fA-F0-9:.]{3,45}$/.test(ip)) {
      lastIP = ip;
      send("~ip " + ip);
    }
    const metric = (value) =>
      (typeof value === "number" ||
        (typeof value === "string" && value.trim())) &&
      Number.isFinite(Number(value))
        ? Number(value)
        : null;
    const values = [
      data.dlStatus,
      data.ulStatus,
      data.pingStatus,
      data.jitterStatus,
    ].map(metric);
    let raw;
    if ([4, 5].includes(data.testState)) {
      clearInterval(watch);
      raw = JSON.stringify(data.testState === 4 ? values : []);
    } else if (live && [1, 2, 3].includes(data.testState)) {
      raw =
        "~" +
        JSON.stringify([
          data.testState,
          ...values,
          metric(data.dlProgress),
          metric(data.ulProgress),
        ]);
      if (raw === last) return;
      last = raw;
    } else return;
    send(raw);
  }, 150);
})();
