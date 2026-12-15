"use strict";
(() => {
  const el = id => document.getElementById(id);
  const chart = el("world"), routes = el("routes"), grids = el("locators");
  const view = chart.viewBox.baseVal;
  function move(x, y) {
    view.x = Math.max(0, Math.min(3600-view.width, x));
    view.y = Math.max(0, Math.min(1800-view.height, y));
  }
  function zoom(scale) {
    const x = view.x + view.width/2, y = view.y + view.height/2;
    view.width = Math.max(112.5, Math.min(3600, view.width*scale));
    view.height = view.width/2;
    move(x-view.width/2,y-view.height/2);
  }
  el("map-plus").onclick = () => zoom(.5);
  el("map-minus").onclick = () => zoom(2);
  el("map-reset").onclick = () => zoom(32);
  el("map-paths").onchange = event => routes.classList.toggle("off", !event.target.checked);
  let drag;
  chart.onpointerdown = event => {
    const title = event.target.querySelector(":scope > title");
    if (title) el("map-info").textContent = title.textContent;
    drag = [event.clientX,event.clientY,view.x,view.y];
    chart.setPointerCapture(event.pointerId);
  };
  chart.onlostpointercapture = () => drag = null;
  chart.onpointermove = event => {
    if (!drag) return;
    const scale = view.width/chart.getBoundingClientRect().width;
    move(drag[2]+(drag[0]-event.clientX)*scale,drag[3]+(drag[1]-event.clientY)*scale);
  };
  function shape(tag, attrs, text) {
    const node = document.createElementNS(chart.namespaceURI,tag);
    for (const [k,v] of Object.entries(attrs)) node.setAttribute(k,v);
    const title = document.createElementNS(chart.namespaceURI,"title");
    title.textContent = text;
    node.append(title);
    return node;
  }
  let pending = false, dirty = false;
  function refresh() {
    dirty = true;
    if (pending || document.hidden) return;
    pending = true;
    setTimeout(async () => {
      dirty = false;
      try {
        const response = await fetch("/messages/map",{cache:"no-store"});
        if (!response.ok) throw Error();
        const {Paths,Squares} = await response.json();
        routes.replaceChildren(...Paths.map(p => shape("path",{d:p.D},p.Label)));
        grids.replaceChildren(...Squares.map(s => shape("rect",{x:s.X,y:s.Y,width:s.W,height:s.H},s.Grid+" · "+s.Calls)));
        el("map-count").textContent = Squares.length+" grids · "+Paths.length+" paths";
      } catch {
        el("map-count").textContent = "Map update unavailable";
      } finally {
        pending = false;
        if (dirty) refresh();
      }
    }, 750);
  }
  source.addEventListener("snapshot",refresh);
  source.addEventListener("decode",refresh);
  document.addEventListener("visibilitychange",()=>{if(dirty)refresh()});
})();
