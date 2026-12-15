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
  let message = "Waiting for data";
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
  table("messages", s.Messages);table("spots", s.Spots);table("channels", s.Channels);
  table("workers", s.Workers);
  table("noise", s.Noise);
  statusUpdate(s.Status);
});
function prepend(id, values) {
  const body = document.getElementById(id);
  if (!body) return;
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
