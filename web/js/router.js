import { S } from "./store.js";

const renderers = [];
let onRouteChange = null;

export function setViewRenderer(fn) { renderers.push(fn); }
export function onRoute(fn) { onRouteChange = fn; }

export function navigate(route, { push = true, replace = false } = {}) {
  if (route.name !== "search" && S.search) {
    S.search = "";
    const input = document.getElementById("searchInput");
    if (input) input.value = "";
  }
  if (push && !replace && S.route) {
    const same = JSON.stringify(S.route) === JSON.stringify(route);
    if (!same) S.history.push(S.route);
    if (S.history.length > 50) S.history.shift();
  }
  S.route = route;
  render();
}

export function back() {
  if (!S.history.length) return;
  S.route = S.history.pop();
  render();
}

export function rerender() { render(); }

function render() {
  for (const r of renderers) r(S.route);
  if (onRouteChange) onRouteChange(S.route);
}
