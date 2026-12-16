"use strict";
const source = new EventSource("/events");
const live = document.getElementById("live");
source.onopen = () => live.textContent = "Live updates connected";
source.onerror = () => live.textContent = "Connection lost · retrying";
function row(values) {
  const tr = document.createElement("tr");
  for (const value of values) tr.insertCell().textContent = value;
  return tr;
}
function table(id, rows) {
  const body = document.getElementById(id);
  if (!body) return;
  if (logs.has(id)) {
    logs.set(id, rows || []);
    scheduleRows();
    return;
  }
  let message = id === "noise" && !rows.length ? "No noise-monitoring inputs configured" : "Waiting for data";
  if (id === "workers") {
    const filters = document.getElementById("worker-filter").elements;
    const total = rows.length;
    rows = rows.filter(values =>
      (!filters.hide_outside.defaultChecked || values[19] !== "out of range") &&
      (!filters.running.defaultChecked || values[3] === "running"));
    document.getElementById("worker-count").textContent = rows.length + " of " + total + " workers";
    if (total) message = "No workers match these filters";
  }
  if (rows.length) body.replaceChildren(...rows.map(row));
  else {
    const empty = row([message]);
    empty.className = "empty";
    empty.cells[0].colSpan = body.closest("table").tHead.rows[0].cells.length;
    body.replaceChildren(empty);
  }
  if (id === "noise") for (const tr of body.rows) {
    if (tr.cells[13]) tr.cells[13].dataset.state = tr.cells[13].textContent;
  }
  if (id === "workers") for (const tr of body.rows) {
    if (tr.cells[3]) tr.cells[3].dataset.state = tr.cells[3].textContent;
  }
}
function statusUpdate(values) {
  for (const el of document.querySelectorAll("[data-stat]")) {
    el.textContent = values[el.dataset.stat];
    if (el.dataset.stat === "alerts") el.dataset.state = el.textContent.includes("spike") ? "spike" : el.textContent === "None" ? "" : "elevated";
    if (el.dataset.stat === "connection") el.dataset.state = el.textContent;
  }
}
function listen(name, fn) {
  source.addEventListener(name, event => fn(JSON.parse(event.data)));
}
listen("snapshot", s => {
  table("tracks",s.CW);table("calls",s.CWSpots);table("messages", s.Messages);table("spots", s.Spots);table("channels", s.Channels);
  table("workers", s.Workers);
  table("noise", s.Noise);
  statusUpdate(s.Status);
});
function prepend(id, values) {
  const body = document.getElementById(id);
  if (!body) return;
  if (logs.has(id)) {
    const data = logs.get(id);
    // A new station at an occupied CW frequency replaces the previous call.
    if (id === "spots" && values[2] === "CW") {
      const old = data.findIndex(r => r[2] === "CW" && r[1] === values[1]);
      if (old !== -1) data.splice(old, 1);
    }
    data.unshift(values);
    if (data.length > 200) data.pop();
    scheduleRows();
    return;
  }
  body.querySelector(".empty")?.remove();
  body.prepend(row(values));
  while (body.rows.length > 200) body.lastElementChild.remove();
}
listen("spot", values => prepend("spots", values));
listen("decode", values => prepend("messages", values));
listen("worker", rows => table("workers", rows));
listen("noise", rows => table("noise", rows));
listen("status", statusUpdate);
listen("spots", rows => table("spots", rows));
listen("channels", rows => table("channels", rows));

const byId = id => document.getElementById(id);
const logs = new Map();
function followCopy() {
  const strips = document.querySelectorAll("#tracks td:nth-child(4) span");
  const widths = Array.from(strips, el => el.scrollWidth);
  strips.forEach((el,i) => el.scrollLeft = widths[i]);
}
const copyTable = document.querySelector(".cw-copy");
if (copyTable) new ResizeObserver(followCopy).observe(copyTable);
let held = false, queued = false;
function scheduleRows() {
  if (held || queued || !logs.size || document.hidden) return;
  queued = true;
  setTimeout(() => {
    queued = false;
    if (!held) drawRows();
  }, 100);
}
function drawRows() {
  const mode = byId("mode")?.value;
  const query = byId("find").value.toUpperCase().trim();
  const counts = new Map();
  const totals = [];
  for (const [id, rows] of logs) {
    const body = byId(id);
    const lines = [];
    let slot = "";
    for (const values of rows) {
      const digital = id === "messages", track = id === "tracks";
      const kind = digital ? values[1] : track ? "CW" : values[2];
      const text = values[digital ? 5 : 3];
      const cq = /(^|\s)CQ\b/.test(text);
      if ((mode && mode !== kind) || (byId("cq")?.checked && !cq) ||
          (query && !values.some(v => v.toUpperCase().includes(query)))) continue;
      const tr = row(digital ? [9,1,4,7,3,2,5,8,6,0].map(i => values[i]) : values);
      if (track) {
        const copy = document.createElement("span");
        copy.textContent = text;
        copy.title = text;
        tr.cells[3].replaceChildren(copy);
      }
      if (digital && slot !== values[9]) {
        slot = values[9];
        tr.className = "boundary";
      }
      const cell = tr.cells[digital ? 6 : 3];
      if (cq) cell.className = "cq";
      else if (digital && /\b(RR73|RRR|73)$/.test(text)) cell.className = "final";
      if (track) tr.cells[6].title = values[6];
      const level = Number(values[track ? 1 : 4]);
      if (Number.isFinite(level)) {
        const signal = tr.cells[track ? 1 : digital ? 2 : 4];
        const bar = document.createElement("meter");
        bar.min = -30;
        bar.max = 40;
        bar.value = level;
        bar.title = level + " dB";
        bar.setAttribute("aria-hidden","true");
        signal.prepend(bar);
        signal.className =
          level >= 0 ? "strong" : level < -15 ? "weak" : "";
      }
      lines.push(tr);
      const label = id === "calls" ? "CW calls" : track ? "CW tracks" : kind;
      counts.set(label, (counts.get(label) || 0) + 1);
    }
    totals.push(lines.length + " / " + rows.length);
    if (!lines.length) {
      const empty = row([rows.length ? "No matches" : "Listening…"]);
      empty.className = "empty";
      empty.cells[0].colSpan = body.closest("table").tHead.rows[0].cells.length;
      lines.push(empty);
    }
    body.replaceChildren(...lines);
    if (id === "tracks") followCopy();
  }
  byId("shown").textContent = totals.join(" · ");
  const panel = document.createElement("dl");
  for (const [mode,count] of counts) {
    const key = document.createElement("dt"), value = document.createElement("dd");
    key.textContent = mode;
    value.textContent = count;
    panel.append(key,value);
  }
  byId("activity").replaceChildren(panel);
}
if (byId("controls")) {
  for (const id of ["messages","spots","tracks","calls"]) {
    const body = byId(id);
    if (!body) continue;
    logs.set(id,Array.from(body.querySelectorAll("tr:not(.empty)"),tr => {
      const cells = Array.from(tr.cells,c => c.textContent);
      return id === "messages" ? [9,1,5,4,2,6,8,3,7,0].map(i => cells[i]) : cells;
    }));
  }
  listen("cw", data => {table("tracks",data[0]);table("calls",data[1]);});
  byId("controls").oninput = scheduleRows;
  byId("hold").onclick = function() {
    held = !held;
    this.setAttribute("aria-pressed",String(held));
    this.textContent = held ? "Resume live" : "Hold rows";
    byId("controls").querySelectorAll("input,select").forEach(el => el.disabled = held);
    scheduleRows();
  };
  document.addEventListener("visibilitychange",scheduleRows);
  drawRows();
}
function clockUTC() { byId("utc").textContent = new Date().toISOString().slice(11,19) + " UTC"; }
clockUTC();
setInterval(clockUTC,1000);
