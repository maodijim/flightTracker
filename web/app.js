const $ = (id) => document.getElementById(id);
const map = L.map("map").setView([22.308, 113.918], 9);
L.tileLayer("https://{s}.basemaps.cartocdn.com/dark_all/{z}/{x}/{y}{r}.png", {
  maxZoom: 19,
  attribution:
    '© <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> © <a href="https://carto.com/attributions">CARTO</a>',
}).addTo(map);
const zone = L.circle(map.getCenter(), {
  color: "#62ebd2",
  weight: 1,
  fillOpacity: 0.035,
  dashArray: "5 7",
}).addTo(map);
const markers = L.layerGroup().addTo(map),
  trail = L.polyline([], { weight: 3, color: "#ffc45e" }).addTo(map);
const coords = (p) => [p.Lat, p.Lon],
  nameOf = (p) => p.Flight || p.Hex.toUpperCase(),
  altitude = (p) =>
    p.Ground ? "地面" : p.Alt == null ? "—" : p.Alt.toLocaleString() + " ft";
const time = (t) => new Date(t).toLocaleTimeString("zh-CN", { hour12: false });
let config,
  planes = [],
  events = [],
  selected,
  logs = false,
  lastID,
  following = true,
  version = 0,
  timer;
function toast(text) {
  $("message").hidden = false;
  $("message").textContent = text;
  clearTimeout(timer);
  timer = setTimeout(() => ($("message").hidden = true), 4000);
}
async function api(url, options) {
  const r = await fetch("/api/" + url, options);
  if (!r.ok) throw Error(await r.text());
  return r.json();
}
function home() {
  map.fitBounds(zone.getBounds(), { padding: [10, 10] });
}
function draw() {
  markers.clearLayers();
  $("list").replaceChildren();
  $("air").textContent = `飞机 · ${planes.length}`;
  $("air").classList.toggle("active", !logs);
  $("log").classList.toggle("active", logs);
  for (const p of planes) {
    const active = p.Hex === selected?.Hex,
      color = active ? "#ffc45e" : p.Ground ? "#abb5c4" : "#5ce9ff";
    const icon = L.divIcon({
      className: "jet",
      iconSize: [26, 26],
      html: `<svg viewBox="0 0 32 32" style="transform:rotate(${p.Track ?? 0}deg)" fill="${color}" stroke="#091521" stroke-width="1"><path d="M16 1Q19 2 19 11L30 18V21L18 18L18 25L23 28V31L16 29L9 31V28L14 25L14 18L2 21V18L13 11Q13 2 16 1Z"/></svg>`,
    });
    L.marker(coords(p), { icon, zIndexOffset: active ? 1000 : 0 })
      .bindTooltip(nameOf(p) + " · " + altitude(p), {
        permanent: active,
        direction: "top",
        offset: [0, -10],
      })
      .on("click", () => choose(p))
      .addTo(markers);
  }
  for (const item of logs ? events : planes) {
    const p = logs ? item.Plane : item,
      row = document.createElement("button");
    row.className = "row" + (selected?.Hex === p.Hex ? " chosen" : "");
    row.innerHTML =
      '<span><b></b><small></small></span><span><strong style="display:inline;font:inherit"></strong><small></small></span>';
    row.querySelector("b").textContent = nameOf(p);
    row.querySelector("small").textContent = [p.Model, p.Reg || p.Hex].join(
      "  ",
    );
    row.querySelector("strong").textContent = logs ? item.Kind : altitude(p);
    row.querySelector("span:last-child small").textContent = logs
      ? new Date(p.At).toLocaleString("zh-CN")
      : p.Speed == null
        ? "—"
        : Math.round(p.Speed) + " kt";
    row.onclick = () => choose(p);
    $("list").append(row);
  }
  if (!$("list").children.length)
    $("list").textContent = logs ? "暂无起降记录" : "等待附近的飞机信号…";
  $("card").hidden = !selected;
  if (selected) {
    const p = selected;
    $("detail").textContent =
      `${nameOf(p)}\n${p.Model || "未知机型"} · ${p.Reg || p.Hex}\n高度 ${altitude(p)} · ${p.Speed ?? "—"} kt\n航向 ${p.Track ?? "—"}°\n${p.Source}\n${planes.some((a) => a.Hex === p.Hex) ? "更新" : "最后信号"} ${time(p.At)}`;
    $("follow").hidden = !p.Flight || p.Flight === config.Flight;
  }
}
async function historyLine() {
  const p = selected;
  trail.setLatLngs([]);
  if (!p) return;
  try {
    const points = await api("history/" + p.Hex);
    if (selected !== p) return;
    const segments = [];
    let prev;
    for (const a of points) {
      if (p.Flight && a.Flight && a.Flight !== p.Flight) {
        prev = null;
        continue;
      }
      if (
        !prev ||
        Date.parse(a.At) - Date.parse(prev.At) > 300000 ||
        Math.abs(a.Lon - prev.Lon) > 180
      )
        segments.push([]);
      segments.at(-1).push(coords(a));
      prev = a;
    }
    trail.setLatLngs(segments);
  } catch {
    toast("轨迹加载失败");
  }
}
function choose(p) {
  following = false;
  selected = p;
  if (p) map.setView(coords(p), Math.max(map.getZoom(), 10));
  draw();
  historyLine();
}
$("home").onclick = () => {
  choose(null);
  home();
};
$("close").onclick = () => choose(null);
$("air").onclick = () => {
  logs = false;
  draw();
};
$("log").onclick = () => {
  logs = true;
  draw();
};
let notify =
  localStorage.notify === "yes" &&
  window.Notification?.permission === "granted";
function notifyLabel() {
  $("notify").textContent = notify ? "关闭起降通知" : "开启起降通知";
}
notifyLabel();
$("notify").onclick = async () => {
  if (
    !notify &&
    (!window.Notification ||
      (await Notification.requestPermission()) !== "granted")
  )
    return toast("请在 HTTPS 或 localhost 下允许通知");
  notify = !notify;
  localStorage.notify = notify ? "yes" : "no";
  notifyLabel();
  if (notify) toast("已开启：追踪时仅提醒指定呼号，否则提醒附近所有起降");
};
function alertEvents() {
  for (const e of events.slice().reverse()) {
    const p = e.Plane;
    if (lastID == null || e.ID <= lastID || !notify) continue;
    if (
      config.Flight
        ? p.Flight !== config.Flight
        : map.distance(coords(p), coords(config)) > config.Radius * 1852
    )
      continue;
    const text = `${nameOf(p)} · ${e.Kind} ${time(p.At)}`;
    toast(text);
    try {
      new Notification(text, { body: p.Reg || p.Hex, tag: "flight-" + e.ID });
    } catch {}
  }
  lastID = events[0]?.ID ?? 0;
}
async function refresh() {
  const id = ++version;
  try {
    const data = await api("state");
    if (id !== version) return;
    const c = data.config,
      changed =
        !config ||
        c.Lat !== config.Lat ||
        c.Lon !== config.Lon ||
        c.Radius !== config.Radius;
    if (c.Flight !== config?.Flight) {
      following = true;
      selected = null;
    }
    config = c;
    planes = data.planes;
    events = data.events;
    if (changed) {
      zone.setLatLng(coords(c)).setRadius(c.Radius * 1852);
      home();
    }
    $("clock").textContent = data.sources
      ? `${time(data.updated)} · 12s`
      : "采集中…";
    $("sources").textContent = Object.entries(data.sources || {})
      .map(([k, v]) => `${k} · ${v}`)
      .join("\n");
    $("keyStatus").textContent = data.keySaved
      ? data.keyEnv
        ? "已保存。清除后将使用环境变量中的密钥。"
        : "已保存。清除后将停用 Airplanes.live。"
      : data.keyEnv
        ? "正在使用环境变量中的密钥。保存后优先使用新密钥。"
        : "尚未配置密钥";
    $("removeKey").hidden = !data.keySaved;
    $("settings").textContent =
      `◎ ${c.Lat.toFixed(3)}, ${c.Lon.toFixed(3)}　${c.Radius} NM　编辑`;
    const target = c.Flight && planes.find((p) => p.Flight === c.Flight);
    $("watch").hidden = !c.Flight;
    $("watch").firstElementChild.textContent =
      c.Flight + (target ? " · 追踪中" : " · 等待信号");
    if (target) {
      planes = [target, ...planes.filter((p) => p !== target)];
      if (following) {
        selected = target;
        map.panTo(coords(target));
      }
    }
    if (selected)
      selected = planes.find((p) => p.Hex === selected.Hex) ?? selected;
    alertEvents();
    draw();
    historyLine();
  } catch (e) {
    $("clock").textContent = "连接异常";
    console.error(e);
  }
}
async function save(change) {
  if (!config) return;
  try {
    await api("config", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ...config, ...change }),
    });
    $("dialog").close();
    following = true;
    await refresh();
  } catch (e) {
    alert(e.message);
  }
}
$("track").onsubmit = (e) => {
  e.preventDefault();
  save({ Flight: $("flight").value });
};
$("stop").onclick = () => {
  save({ Flight: "" });
  $("flight").value = "";
  home();
};
$("follow").onclick = () => save({ Flight: selected.Flight });
function setCoords(lat, lon) {
  $("lat").value = lat.toFixed(5);
  $("lon").value = lon.toFixed(5);
}
$("settings").onclick = () => {
  setCoords(config.Lat, config.Lon);
  $("radius").value = config.Radius;
  $("dialog").showModal();
};
$("cancel").onclick = () => $("dialog").close();
$("center").onclick = () => {
  const c = map.getCenter().wrap();
  setCoords(c.lat, c.lng);
};
$("locate").onclick = () => {
  if (!navigator.geolocation) return alert("请使用 HTTPS 或 localhost");
  navigator.geolocation.getCurrentPosition(
    (p) => setCoords(p.coords.latitude, p.coords.longitude),
    () => alert("无法定位，请手动输入坐标"),
  );
};
$("area").onsubmit = (e) => {
  e.preventDefault();
  save({
    Lat: +$("lat").value,
    Lon: +$("lon").value,
    Radius: +$("radius").value,
  });
};
$("keySettings").onclick = () => $("keyDialog").showModal();
$("cancelKey").onclick = () => $("keyDialog").close();
$("keyDialog").onclose = () => $("keyForm").reset();
async function changeKey(clear) {
  const buttons = document.querySelectorAll("#keyForm button");
  buttons.forEach((b) => (b.disabled = true));
  try {
    await api(
      "airplanes-key",
      clear
        ? { method: "DELETE" }
        : {
            method: "PUT",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ key: $("apiKey").value.trim() }),
          },
    );
    $("keyDialog").close();
    toast(clear ? "已清除保存的密钥" : "密钥已保存，下一轮采集时验证");
    await refresh();
  } catch (e) {
    alert(e.message);
  } finally {
    buttons.forEach((b) => (b.disabled = false));
  }
}
$("keyForm").onsubmit = (e) => {
  e.preventDefault();
  changeKey(false);
};
$("removeKey").onclick = () => {
  if (confirm("确认清除已保存的 Airplanes.live 密钥？")) changeKey(true);
};
refresh();
setInterval(refresh, 12000);
