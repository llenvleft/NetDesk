// Original device drawings, in a common 72 × 60 coordinate system.
const rect = (x, y, w, h, c, r = 2) =>
  `<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="${r}" fill="${c}"/>`;
const dot = (x, y, r, fill) =>
  `<circle cx="${x}" cy="${y}" r="${r}" fill="${fill}"/>`;
const path = (d, fill, stroke = "none", width = 2) =>
  `<path d="${d}" fill="${fill}" stroke="${stroke}" stroke-width="${width}" stroke-linecap="round" stroke-linejoin="round"/>`;
const line = (d, color = "#fff", w = 2) => path(d, "none", color, w);
const repeat = (n, f) => Array.from({ length: n }, (_, i) => f(i)).join("");
const ink = "#204465",
  sky = "#5ab3ed",
  ice = "#d4edff",
  mint = "#53e7c0";
const chassis = (top, front, side) =>
  path("M5 22L18 12H66V37L54 48H5Z", side) +
  path("M5 22L18 12H66L54 23H5Z", top) +
  rect(5, 22, 49, 26, front, 2);
const rack = (y) =>
  rect(10, y, 52, 14, ink, 3) +
  rect(12, y + 1, 48, 10, "#4579a4") +
  dot(18, y + 6, 2, mint) +
  line(`M38 ${y + 6}h16`, "#a2d5ed", 2);
const display =
  rect(9, 7, 54, 37, ink, 4) +
  rect(12, 10, 48, 30, "#63b2ef", 1) +
  path("M12 35L37 10H60V40H12Z", "#3887d3") +
  path("M33 40L60 16V40Z", "#2e71ba");
const signal = (c) =>
  line("M20 17Q36 3 52 17M26 23Q36 14 46 23M32 29Q36 25 40 29", c, 3.4) +
  dot(36, 35, 2.5, c);
const shield =
  path("M36 4L59 12V28Q58 45 36 56Q14 45 13 28V12Z", "#284e83") +
  path("M36 8L55 15V28Q54 42 36 51Z", "#497cc5");
// Small, distinct silhouettes for the security equipment library.
const gatewayPair = (reverse) =>
  repeat(2, (i) => {
    const x = 5 + i * 41;
    return (
      rect(x, 9, 21, 42, i ? "#196992" : "#087e78", 4) +
      rect(x + 3, 12, 15, 8, i ? "#64c1ed" : "#70dfc0") +
      repeat(3, (j) => rect(x + 4, 25 + 6 * j, 13, 3, "#15394d")) +
      dot(x + 6, 46, 1.6, mint)
    );
  }) +
  line("M28 23h15l-4-4m4 4-4 4", "#148c80", 3) +
  line(
    reverse ? "M44 37H29l4-4m-4 4 4 4" : "M28 37h15l-4-4m4 4-4 4",
    "#3079b5",
    3,
  );
const magnifier =
  dot(46, 34, 13, "#fcfbef") +
  dot(46, 34, 10, "#208695") +
  dot(46, 34, 7, "#ccf5fa") +
  line("M54 43l10 10", "#124a69", 5);
const lock =
  rect(38, 34, 25, 20, "#f0a535", 4) +
  line("M43 34v-5a7.5 7.5 0 0 1 15 0v5", "#ffd278", 4) +
  dot(50, 42, 2.8, ink) +
  line("M50 44v4", ink);
const verify =
  path("M37 26L51 21L66 26V39Q65 50 51 56Q37 50 37 39Z", "#0f977f") +
  line("M44 37l5 6 10-12", "#e6fff7", 3);
const paper =
  rect(13, 5, 39, 50, "#3b72a2", 4) +
  rect(17, 9, 31, 42, ice) +
  repeat(4, (i) => rect(22, 15 + i * 9, i === 0 ? 16 : 21, 3, "#4887ad"));
const secureIcons = [
  ["isolation", "网闸", gatewayPair(true)],
  [
    "diode",
    "单向光闸",
    gatewayPair(false) + line("M36 10v5m0 30v5", "#df9446", 3),
  ],
  [
    "bastion",
    "堡垒机",
    path("M9 9H19V18H29V9H41V18H51V9H62V27L56 32V54H15V32L9 27Z", "#385986") +
      rect(15, 28, 41, 5, "#6ea0cc") +
      path("M27 54V42a9 9 0 0 1 18 0v12Z", "#142f52") +
      rect(30, 37, 12, 17, "#e1b052") +
      dot(36, 44, 2, ink),
  ],
  [
    "waf",
    "WAF",
    rect(6, 8, 53, 40, "#315892", 5) +
      rect(10, 19, 45, 24, ice) +
      repeat(3, (i) => dot(13 + i * 6, 14, 1.7, mint)) +
      line("M21 25l-6 6 6 6m8-12 6 6-6 6", "#4380bb", 2.6) +
      verify,
  ],
  [
    "ids",
    "入侵检测",
    dot(32, 30, 26, ink) +
      dot(32, 30, 22, "#14897e") +
      line("M32 10v40m-20-20h40M32 30L48 16", "#a0f4e4", 1.6) +
      path("M32 30L32 10Q42 10 48 17Z", "#51d6b3") +
      dot(22, 36, 3, mint) +
      dot(44, 23, 4, "#ffbe54") +
      magnifier,
  ],
  [
    "ips",
    "入侵防御",
    shield +
      path("M29 14H43L51 22V35L43 43H29L21 35V22Z", "#f46f53") +
      line("M28 28h16", "#fff", 4),
  ],
  [
    "nac",
    "准入控制",
    rect(5, 10, 54, 39, "#386997", 5) +
      rect(9, 15, 46, 28, ice) +
      dot(21, 24, 5, "#457bb0") +
      path("M12 39Q13 28 21 31Q29 28 30 39Z", "#457bb0") +
      line("M33 21h14m-14 6h8", "#79abcd") +
      verify,
  ],
  [
    "ddos",
    "抗 DDoS",
    path("M31 6L6 24L13 28L31 13Z", "#7298c2") +
      path("M10 32L28 19L36 24L18 38Z", "#4f77a8") +
      path("M20 42L37 29L45 34L29 48Z", "#335984") +
      path("M34 8L51 3L67 9V28Q64 45 50 54Q34 43 34 28Z", "#108d8c") +
      path("M51 12L41 30H50L47 43L61 22H52L57 12Z", "#fff1b0"),
  ],
  ["log", "日志审计", paper + magnifier],
  [
    "db-audit",
    "数据库审计",
    repeat(
      3,
      (i) =>
        `<g transform="translate(-6 ${i * 13})">` +
        path("M13 14H57V23C57 34 13 34 13 23Z", "#476699") +
        '<ellipse cx="35" cy="14" rx="22" ry="8" fill="#82acd6"/></g>',
    ) + magnifier,
  ],
  ["dlp", "数据防泄漏", paper + lock],
  [
    "hsm",
    "加密机",
    chassis("#938fd9", "#6255a8", "#473e87") +
      repeat(3, (i) => dot(13 + i * 7, 30, 2, mint)) +
      line("M12 40h15", "#c0bff9", 3) +
      lock,
  ],
  ["edr", "终端防护", display + rect(21, 46, 31, 5, ink) + verify],
  [
    "soc",
    "态势感知",
    rect(4, 7, 64, 43, ink, 5) +
      rect(8, 11, 56, 34, "#215478") +
      line("M12 32h10l7-14 10 22 7-15 6 7h9", mint, 3) +
      dot(46, 25, 3, "#ffbd63") +
      rect(25, 51, 22, 4, "#3a74a2"),
  ],
  [
    "webfilter",
    "行为管理",
    dot(31, 29, 23, "#4283c8") +
      line("M9 29h44M31 7Q10 29 31 51Q52 29 31 7M12 19h37m-37 20h37", ice) +
      path("M33 25H68L55 40V51L45 56V40Z", "#795bb5") +
      line("M39 29h22", "#d8c5fe", 2.6),
  ],
  [
    "security-gw",
    "安全网关",
    chassis("#52bdb3", "#147e7b", "#0c565b") +
      line("M10 30h20l-5-4m5 4-5 4M31 40H12l5-4m-5 4 5 4", ice) +
      verify,
  ],
];

export const builtins = [
  [
    "router",
    "路由器",
    path("M7 20H65V39C65 55 7 55 7 39Z", "#205eaa") +
      path("M7 27C7 43 65 43 65 27V34C65 50 7 50 7 34Z", "#307acd") +
      '<ellipse cx="36" cy="20" rx="29" ry="13" fill="#449aec"/>' +
      line(
        "M21 20h30m-5-4 6 4-6 4m-20-8-6 4 6 4m10-13v18m-5-14 5-4 5 4m-10 10 5 4 5-4",
      ) +
      dot(22, 42, 1.6, mint) +
      dot(28, 43, 1.6, mint),
  ],
  [
    "switch",
    "交换机",
    chassis("#65cabb", "#168e87", "#0d5d64") +
      line("M18 30h23m-4-3 4 3-4 3m-15 0-4-3 4-3") +
      repeat(
        6,
        (i) =>
          rect(10 + 7 * i, 37, 5, 6, "#123e50", 0.6) +
          rect(11 + 7 * i, 37, 3, 1, mint, 0),
      ) +
      line("M58 29l4-4m-4 9 4-4m-4 9 4-4", "#499a9d", 1.6),
  ],
  [
    "firewall",
    "防火墙",
    path("M8 14L18 7H64V44L55 52H8Z", "#ba493b") +
      path("M8 14L18 7H64L55 14Z", "#ffad75") +
      rect(8, 14, 47, 38, "#ed714b") +
      line(
        "M9 23h45M9 33h45M9 43h45M22 14v9m19-9v9M32 23v10m-10 0v10m19-10v10M32 43v9",
        "#ffdfbc",
        2.2,
      ) +
      line("M56 23l7-6m-7 16 7-6m-7 16 7-6", "#da7157"),
  ],
  [
    "gateway",
    "VPN 网关",
    shield +
      rect(26, 25, 20, 14, "#e3f1ff", 3) +
      line("M30 25v-4a6 6 0 0 1 12 0v4", "#e3f1ff", 3) +
      dot(36, 31, 2, ink) +
      line("M36 31v4", ink),
  ],
  [
    "cloud",
    "互联网",
    path(
      "M17 49C1 49 0 28 14 25C15 5 43 2 49 20C68 15 78 48 56 49Z",
      "#458cd4",
    ) +
      path(
        "M17 44C1 44 1 26 15 23C19 4 44 5 49 20C67 16 76 44 55 44Z",
        "#7bc3f9",
      ) +
      line("M19 34h34m-6-5 6 5-6 5M24 25h16m-10-5-6 5 6 5", "#fff", 2.4),
  ],
  [
    "ap",
    "无线 AP",
    path("M12 36H60L66 45Q66 52 59 52H13Q6 52 6 45Z", "#108578") +
      rect(7, 38, 58, 9, "#77d7c2", 5) +
      dot(36, 45, 2, "#e7fff7") +
      signal("#129f90"),
  ],
  [
    "server",
    "服务器",
    path("M10 14L20 6H62V47L55 54H10Z", "#7daacd") +
      rack(12) +
      rack(27) +
      rack(42),
  ],
  [
    "db",
    "数据库",
    repeat(
      3,
      (i) =>
        `<g transform="translate(0,${i * 14})">` +
        path("M13 13H59V22C59 34 13 34 13 22Z", "#6255ae") +
        '<ellipse cx="36" cy="13" rx="23" ry="9" fill="#998be7"/>' +
        dot(50, 22, 1.4, "#ebe4ff") +
        "</g>",
    ),
  ],
  [
    "storage",
    "存储",
    chassis("#84b3d1", "#365d82", "#234465") +
      repeat(
        4,
        (i) =>
          rect(10 + i * 10, 26, 8, 18, "#163b57", 1) +
          line(`M${14 + i * 10} 30v6`, "#8eb5cf") +
          dot(14 + i * 10, 40, 1.3, mint),
      ),
  ],
  [
    "balance",
    "负载均衡",
    chassis("#aaa0ed", "#7863ce", "#4e4090") +
      line("M29 27v7m-14 6v-6h28v6m-14-6v6") +
      [15, 29, 43].map((x) => dot(x, 40, 3, "#edeaff")).join("") +
      dot(29, 28, 3, "white"),
  ],
  [
    "pc",
    "工作站",
    rect(31, 43, 10, 9, "#7798b0") +
      rect(21, 51, 30, 4, ink) +
      display +
      dot(36, 42, 1, mint),
  ],
  [
    "laptop",
    "笔记本",
    display +
      path("M9 44H63L70 51L66 54H6L2 51Z", "#83a8c4") +
      path("M2 51H70L66 54H6Z", ink) +
      rect(28, 46, 16, 3, ice),
  ],
  [
    "phone",
    "手机",
    rect(20, 3, 32, 54, ink, 6) +
      rect(23, 6, 26, 47, "#59c5b6", 4) +
      rect(30, 5, 12, 4, ink) +
      line("M32 49h8") +
      line("M27 26Q36 18 45 26m-14 5q5-5 10 0", "#fff", 2.3) +
      dot(36, 36, 2, "white"),
  ],
  [
    "printer",
    "打印机",
    rect(17, 5, 38, 27, "#b2cfe3") +
      rect(21, 6, 30, 15, "#eff8ff") +
      rect(6, 19, 60, 26, ink, 5) +
      rect(7, 20, 58, 13, "#628fb1", 4) +
      dot(55, 26, 2, mint) +
      rect(14, 36, 44, 7, "#0a2d44") +
      rect(18, 39, 36, 16, ice) +
      line("M24 44h24m-24 5h15", "#759dbb", 1.5),
  ],
  [
    "camera",
    "摄像头",
    line("M38 32v13l-18 6m0-6v10", ink, 6) +
      path("M11 9H61L54 33H14Z", "#6099ba") +
      rect(7, 9, 58, 8, ink, 3) +
      dot(48, 28, 14, ink) +
      dot(48, 28, 9, "#122b46") +
      dot(48, 28, 5, sky) +
      dot(46, 26, 2, "white"),
  ],
  [
    "site",
    "办公楼",
    rect(7, 24, 22, 29, "#577fa4") +
      rect(24, 6, 33, 47, "#255c88") +
      path("M57 6L65 14V53H57Z", ink) +
      repeat(
        4,
        (i) =>
          rect(30, 12 + i * 9, 8, 5, ice, 1) +
          rect(43, 12 + i * 9, 8, 5, sky, 1),
      ) +
      repeat(3, (i) => rect(12, 29 + i * 8, 7, 4, ice, 1)) +
      rect(4, 52, 64, 3, ink),
  ],
  ...secureIcons,
].map(([id, name, svg]) => ({
  id,
  name,
  svg,
  group:
    secureIcons.some((row) => row[0] === id) ||
    id === "firewall" ||
    id === "gateway"
      ? "安全设备"
      : ["router", "switch", "cloud", "ap", "balance"].includes(id)
        ? "网络设备"
        : "服务与终端",
}));
