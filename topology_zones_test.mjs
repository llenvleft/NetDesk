// Run with node --test topology_zones_test.mjs (Node 22.7+).
import { test } from "node:test";
import assert from "node:assert/strict";

// lib.js reads the document hash and installs UI error listeners on import.
globalThis.location = { hash: "" };
globalThis.window = { addEventListener() {} };
const { initial, workspace, bounds, artwork } = await import(
  "./web/topology-model.js"
);
const { builtins } = await import("./web/topology-art.js");
const items = new Map(builtins.map((icon) => [icon.id, icon]));
const zone = { name: "DMZ <A> & B", color: "#057877", members: [0, 1] };

test("legacy maps and custom zones round trip", () => {
  const data = initial();
  delete data.maps[0].zones;
  const restored = workspace(data);
  assert.deepEqual(restored.maps[0].zones, []);
  restored.maps[0].zones.push(zone);
  assert.deepEqual(workspace(JSON.parse(JSON.stringify(restored))), restored);
});

test("reject invalid colors, stale and duplicate memberships", () => {
  for (const zones of [
    [{ ...zone, color: "url(#bad)" }],
    [{ ...zone, members: [-1] }],
    [{ ...zone, members: [9] }],
    [{ ...zone, members: [] }],
    [{ ...zone, members: [1, 1] }],
    [zone, { ...zone, members: [1, 2] }],
  ]) {
    const data = initial();
    data.maps[0].zones = zones;
    assert.throws(() => workspace(data), /拓扑文件格式错误/);
  }
});

test("zone title is escaped and region follows the topmost device within export bounds", () => {
  const doc = initial().maps[0];
  doc.links = [];
  const before = bounds(doc);
  doc.zones = [zone];
  const placed = bounds(doc);
  assert.ok(placed.top < before.top);
  doc.nodes[0].y -= 200;
  assert.equal(bounds(doc).top, placed.top - 200);
  const svg = artwork(doc, items);
  assert.match(svg, /DMZ &lt;A&gt; &amp; B/);
  assert.match(svg, /fill="#057877"/);
  assert.ok(svg.indexOf("data-zone=") < svg.indexOf("data-node="));
});

const { polygonError, inPolygon } = await import("./web/topology-shapes.js");
const corners = [
  [-350, -100],
  [100, -100],
  [100, 80],
  [-140, 80],
  [-140, 290],
  [-350, 290],
].map(([x, y]) => ({ x, y }));

test("concave polygon selects the intended arm, notch and boundary in either winding", () => {
  for (const polygon of [corners, corners.slice().reverse()]) {
    assert.equal(polygonError(polygon), "");
    assert.ok(inPolygon({ x: -245, y: 175 }, polygon));
    assert.ok(inPolygon({ x: -140, y: 175 }, polygon));
    assert.ok(inPolygon({ x: 0, y: 0 }, polygon));
    assert.ok(!inPolygon({ x: 0, y: 175 }, polygon));
  }
});

test("reject crossings, degenerate segments and untrusted shape fields", () => {
  const [a, b, c, d] = corners;
  for (const fields of [
    { shape: "other" },
    { shape: "ellipse", points: corners },
    { shape: "polygon", points: [a, b, c, b] },
    { shape: "polygon", points: [a, c, b, d] },
    { shape: "polygon", points: [a, b] },
    { shape: "polygon", points: [a, b, { x: NaN, y: 25 }] },
    { shape: "polygon", points: [a, b, { x: "25", y: 20 }] },
    { shape: "polygon", points: Array(129).fill(c) },
  ]) {
    const data = initial();
    data.maps[0].zones = [{ ...zone, ...fields }];
    assert.throws(() => workspace(data), /拓扑文件格式错误/);
  }
});

test("polygon outline survives export independently of member bounds and presets", () => {
  const data = initial(),
    doc = data.maps[0];
  doc.zones = [
    { ...zone, members: [0, 1, 3], shape: "polygon", points: corners },
    { name: "办公区", color: "#124578", members: [7, 8], shape: "ellipse" },
  ];
  const model = workspace(JSON.parse(JSON.stringify(data))).maps[0];
  assert.deepEqual(model.zones, doc.zones);
  const svg = artwork(model, items);
  assert.match(svg, /<polygon points="-350,-100 100,-100/);
  assert.match(svg, /<ellipse cx="122.5"/);
  assert.ok(bounds(model).top <= -130);
  assert.ok(!svg.includes("data-vertex"));
});
