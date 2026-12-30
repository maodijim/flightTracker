const $ = (id) => document.getElementById(id);
const mapViewKey = "mapView";
const maxMapZoom = 19;
function loadMapView() {
  try {
    const view = JSON.parse(localStorage.getItem(mapViewKey));
    if (
      view &&
      Number.isFinite(view.lat) && Math.abs(view.lat) <= 90 &&
      Number.isFinite(view.lng) &&
      Number.isInteger(view.zoom) && view.zoom >= 0 && view.zoom <= maxMapZoom
    ) return view;
  } catch { /* Use the default view if storage cannot be read. */ }
  return null;
}
let mapView = loadMapView();
const map = L.map("map").setView(
  mapView ? [mapView.lat, mapView.lng] : [22.308, 113.918],
  mapView?.zoom ?? 9,
);
map.on("moveend", () => {
  const { lat, lng } = map.getCenter();
  const zoom = map.getZoom();
  mapView = { lat, lng, zoom };
  try {
    localStorage.setItem(mapViewKey, JSON.stringify(mapView));
  } catch { /* Keep the map usable if storage cannot be written. */ }
});
const osmCredit =
  '© <a href="https://www.openstreetmap.org/copyright">OpenStreetMap contributors</a>';
const tiles = L.tileLayer("https://tile.openstreetmap.org/{z}/{x}/{y}.png", {
  maxZoom: maxMapZoom,
  attribution: osmCredit,
});
let tileFailures = 0;
tiles.on("tileload", () => {
  tileFailures = 0;
});
tiles.on("tileerror", () => {
  if (++tileFailures === 3)
    toast(t("Map unavailable. Check your connection and reload."));
});
function setBasemap(theme) {
  $("basemap").value = theme;
  $("map").classList.toggle("dark-map", theme === "dark");
}
$("basemap").onchange = () => {
  localStorage.basemap = $("basemap").value;
  setBasemap($("basemap").value);
};
const zones = L.featureGroup().addTo(map);
const markers = L.layerGroup().addTo(map),
  trail = L.polyline([], { weight: 3, color: "#ffc45e" }).addTo(map);
const signalGaps = L.polyline([], {
  color: "#ffc45e",
  weight: 3,
  dashArray: "1 7",
  lineCap: "round",
  interactive: false,
}).addTo(map);
function splitTrack(prev, next, gaps) {
  if (!prev || Math.abs(next.Lon - prev.Lon) > 180) return true;
  if (Date.parse(next.At) - Date.parse(prev.At) <= 300000) return false;
  if (prev.Flight === next.Flight) gaps.push([coords(prev), coords(next)]);
  return true;
}
const remainingTrack = L.polyline([], {
  weight: 3,
  color: "#ffc45e",
  opacity: 0.55,
  dashArray: "6 6",
  interactive: false,
});

const helicopterTypes = new Set(`A109 A119 A139 A169 A189 AS32 AS50 AS55 AS65 B06 B105 B212 B222 B230 B407 B412 B429 B430 B505 B525 BK17 EC20 EC25 EC30 EC35 EC45 EC55 EC75 H125 H130 H135 H145 H160 H175 H215 H225 H47 H60 H64 H65 MD52 MD60 MD90 MI8 MI17 R22 R44 R66 S61 S64 S70 S76 S92 UH1`.split(" "));
const silhouettes = {
  plane: 'M16 1Q19 2 19 11L30 18V21L18 18L18 25L23 28V31L16 29L9 31V28L14 25L14 18L2 21V18L13 11Q13 2 16 1Z',
  helicopter: 'M14 17H18L17 26H22V29H17V31H15V29H10V26H15Z M10 12C10 0 22 0 22 12C22 23 10 23 10 12Z M4 3L6 1L16 10L26 1L28 3L18 12L28 21L26 23L16 14L6 23L4 21L14 12Z',
  balloon: 'M12 24C11 21 5 18 5 11A11 10 0 0 1 27 11C27 18 21 21 20 24Z M12 26H20L19 31H13Z M15 3Q7 11 15 23 M17 3Q25 11 17 23',
};
function aircraftKind(p, replay) {
  if (/^HBAL\d+$/i.test(p.Flight)) return "balloon";
  if (p.Category === "A7") return "helicopter";
  const hex = p.Hex?.toLowerCase();
  let code = p.Model;
  if (!code && hex) {
    const previous = replay?.aircraft?.hex === hex ? replay.aircraft : null;
    for (const a of [p.Metadata, previous, aircraftCache.get(hex)?.data]) {
      if (!a?.icao_type || (a.mode_s && a.mode_s.toLowerCase() !== hex) ||
          (p.Reg && a.registration && p.Reg !== a.registration)) continue;
      code = a.icao_type;
      break;
    }
  }
  code = code?.trim().toUpperCase();
  if (code === "BALL" || (p.Category === "B2" && code !== "SHIP")) return "balloon";
  return helicopterTypes.has(code) ? "helicopter" : "plane";
}
function aircraftIcon(color, p, size = 26, kind = aircraftKind(p)) {
  const heading = kind === "balloon" ? 0 : Number(p.Track) || 0;
  return L.divIcon({
    className: `jet ${kind}`,
    iconSize: [size, size],
    iconAnchor: [size / 2, size / 2],
    html: `<svg width="${size}" height="${size}" viewBox="0 0 32 32" style="display:block;transform-origin:center;transform:rotate(${heading}deg)" fill="${color}" stroke="#091521" stroke-width="1"><path d="${silhouettes[kind]}"/></svg>`,
  });
}
const destinationLine = L.polyline([], {
  color: "#a855f7",
  weight: 3,
  dashArray: "8 7",
  interactive: false,
}).addTo(map);

const originGap = L.polyline([], {
  color: "#ffc45e",
  weight: 3,
  dashArray: "1 7",
  lineCap: "round",
  interactive: false,
}).addTo(map);
let firstSample;
function drawProgress(origin, destination) {
  const bar = $("flightProgress");
  bar.hidden = true;
  originGap.setLatLngs([]);
  if (!selected || !origin?.position) return;
  const from = origin.position,
    here = coords(estimate || selected);
  const start = firstSample || selected;
  if (map.distance(from, coords(start)) > 0) {
    const lon = from[1] + 360 * Math.round((start.Lon - from[1]) / 360);
    originGap.setLatLngs([[from[0], lon], coords(start)]);
  }
  if (!destination?.position) return;
  const flown = map.distance(from, here),
    left = map.distance(here, destination.position);
  if (!Number.isFinite(flown + left) || !(flown + left)) return;
  const percent =
    selected.Ground && Math.min(flown, left) < 5000
      ? flown < left
        ? 0
        : 100
      : Math.round((100 * flown) / (flown + left));
  for (const [id, a] of [
    ["progressFrom", origin],
    ["progressTo", destination],
  ]) {
    const code = a.iata_code || a.icao_code;
    $(id).textContent = code;
    $(id).title = a.name;
    $(id).onclick = () => visitAirport(code);
  }
  bar.hidden = false;
  bar.title = `${t("Estimated distance progress")}: ${percent}%`;
  bar.style.setProperty("--progress", `${percent}%`);
  $("progressRail").setAttribute(
    "aria-label",
    t("Estimated distance progress"),
  );
  $("progressRail").setAttribute("aria-valuenow", percent);
}
const predictedLayer = L.layerGroup().addTo(map);
let estimate = null;
let cameraPaused = false;
function pauseCamera() {
  if (playback || (!selected && !following)) return;
  cameraPaused = true;
  if (lastState) renderMonitors(lastState);
}
map.on("dragstart", pauseCamera);
map.getContainer().addEventListener("keydown", (e) => {
  if (e.key.startsWith("Arrow")) pauseCamera();
});
function arrivalLabel(p) {
  const last = lastState?.lastKnown?.[p.Flight];
  const state = lastState?.arrivals?.[p.Flight];
  return !playback && state && last?.Hex === p.Hex && last.At === p.At ? t(state) : "";
}
function drawPrediction() {
  const previous = estimate;
  predictedLayer.clearLayers();
  estimate =
    selected && !selectedIsLive() && !playback
      ? predictPosition(selected, mapDestination)
      : null;
  $("estimate").hidden = !estimate;
  if (!estimate) {
    if (!cameraPaused && previous && selected) map.panTo(coords(selected), { animate: false });
    return;
  }
  const label = t(
    estimate.stopped ? "Prediction ended near destination · Arrival unconfirmed" :
    estimate.minutes >= 360 ? "Estimated · Very low confidence" :
    estimate.minutes >= 30 ? "Estimated · Low confidence" : "Estimated",
  );
  $("estimate").textContent =
    label +
    " · " +
    t("Signal lost {0} min ago · ~{1} NM", estimate.minutes, estimate.nm);
  const orange = "#ff922b";
  L.polyline(estimate.path, {
    color: orange,
    dashArray: "7 6",
    weight: 3,
    interactive: false,
  }).addTo(predictedLayer);
  L.marker(coords(estimate), {
    icon: aircraftIcon(orange, estimate, 30, aircraftKind(selected)),
    zIndexOffset: 1200,
  })
    .bindTooltip(`${nameOf(selected)} · ${label}`, {
      permanent: true,
      direction: "bottom",
      offset: [0, 12],
    })
    .addTo(predictedLayer);
  if (!cameraPaused && (!previous || following || previous.routed !== estimate.routed))
    map.panTo(coords(estimate), { animate: false });
}
function drawDestinationLine() {
  if (!selected || !mapDestination) {
    destinationLine.setLatLngs([]);
    return;
  }
  const [lat, lon] = mapDestination;
  // Use the nearest world copy for flights crossing the date line.
  const start = estimate || selected;
  const end = lon + 360 * Math.round((start.Lon - lon) / 360);
  destinationLine.setLatLngs([coords(start), [lat, end]]);
}
const coords = (p) => [p.Lat, p.Lon],
  nameOf = (p) => p.Flight || p.Hex.toUpperCase(),
  altitude = (p) =>
    p.Ground
      ? t("Ground")
      : p.Alt == null
        ? "—"
        : p.Alt.toLocaleString(locale) + " ft";
const time = (date) =>
  new Date(date).toLocaleTimeString(locale, { hourCycle: "h23" });
const recordedTime = (date) =>
  new Date(date).toLocaleString(locale, { hourCycle: "h23" });
let playback = null,
  archiveRequest = 0;
let config,
  planes = [],
  events = [],
  selected,
  logs = false,
  lastID,
  following = "",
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
  if (!r.ok) throw Error(apiLabel((await r.text()).trim()));
  return r.json();
}
function home(area) {
  const view = area
    ? L.latLng(coords(area)).toBounds(area.Radius * 3704)
    : zones.getBounds();
  if (!area)
    for (const p of planes)
      if (trackedKey(p)) view.extend(coords(p));
  if (view.isValid())
    map.fitBounds(view, { padding: [12, 12], animate: false });
}
function drawAreas() {
  zones.clearLayers();
  config.Areas.forEach((a, i) => {
    const color = ["#62ebd2", "#759bff", "#e9a2ff", "#ffad73"][i];
    L.circle(coords(a), {
      radius: a.Radius * 1852,
      color,
      weight: 2,
      fillOpacity: 0.045,
      dashArray: "5 7",
      interactive: false,
    }).addTo(zones);
    const label = document.createElement("span");
    label.textContent = a.Airport || `#${i + 1}`;
    L.circleMarker(coords(a), {
      radius: 5,
      color: "#13283c",
      fillColor: color,
      fillOpacity: 1,
      weight: 2,
    })
      .addTo(zones)
      .bindTooltip(label, { permanent: true, direction: "bottom" });
  });
}
const focusTab = Array.from(crypto.getRandomValues(new Uint32Array(4))).join(
  "-",
);
const focusRing = L.circle([0, 0], {
  radius: 30 * 1852,
  color: "#ffc45e",
  weight: 1,
  dashArray: "4 6",
  fillOpacity: 0.035,
  interactive: false,
});
let focusKey = "",
  focusQueue = Promise.resolve();
function aircraftKey(p) {
  return "@" + p.Hex.toUpperCase();
}
function matchesTarget(key, p) {
  return key.startsWith("@") ? key === aircraftKey(p) : key === p.Flight;
}
function trackedKey(p, c = config) {
  return c?.Flights.find(key => !c.Paused?.includes(key) && matchesTarget(key, p));
}
function focusedPlane() {
  if (playback) return null;
  if (!selected || !config || !/^[a-f0-9]{6}$/.test(selected.Hex)) return null;
  if (!trackedKey(selected) && config.Paused?.some(key => matchesTarget(key, selected))) return null;
  return planes.find(
    (p) =>
      p.Hex === selected.Hex &&
      p.Flight === selected.Flight &&
      Date.now() - Date.parse(p.At) < 60000,
  );
}
function syncFocus(renew = false) {
  const p = document.hidden ? null : focusedPlane();
  const flight = p && (trackedKey(p) || aircraftKey(p));
  const key = p ? `${flight}:${p.Hex}` : "";
  const changed = key !== focusKey;
  if (!changed && (!renew || !key)) return;
  focusKey = key;
  const body = JSON.stringify({
    Tab: focusTab,
    Flight: flight,
    Hex: p?.Hex,
  });
  focusQueue = focusQueue
    .then(async () => {
      if (key !== focusKey) return;
      const response = await fetch("/api/focus", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body,
        keepalive: true,
      });
      if (!response.ok) throw Error();
      if (changed && key === focusKey && !document.hidden) refresh();
    })
    .catch(() => {
      if (key && key === focusKey) toast(t("Nearby traffic unavailable"));
    });
}
document.addEventListener("visibilitychange", () => syncFocus(true));
function selectedIsLive() {
  return (
    selected &&
    planes.some((p) => p.Hex === selected.Hex && p.At === selected.At)
  );
}
const aircraftCache = new Map();
function aircraftLabel(p, lookup = false, replay = null) {
  const hex = p.Hex?.toLowerCase();
  let entry = aircraftCache.get(hex);
  if (
    lookup &&
    /^[a-f0-9]{6}$/.test(hex) &&
    (!entry || entry.until < Date.now())
  ) {
    entry = { until: Infinity };
    if (aircraftCache.size >= 500)
      aircraftCache.delete(aircraftCache.keys().next().value);
    aircraftCache.set(hex, entry);
    api(`aircraft/${hex}`)
      .then((a) => {
        if (a?.mode_s?.toLowerCase() === hex) entry.data = a;
      })
      .catch(() => {})
      .finally(() => {
        entry.until = Date.now() + (entry.data ? 86400000 : 600000);
        if (
          selected?.Hex?.toLowerCase() === hex ||
          playback?.aircraft?.hex === hex
        )
          draw();
      });
  }
  let reg = p.Reg, code = p.Model, model = "";
  // Only remember identities encountered while rendering this replay.
  const previous = hex && replay?.aircraft?.hex === hex ? replay.aircraft : null;
  for (const a of [p.Metadata, previous, entry?.data]) {
    if (!a || (a.mode_s && a.mode_s.toLowerCase() !== hex) ||
        (reg && a.registration && reg !== a.registration) ||
        (code && a.icao_type && code !== a.icao_type)) continue;
    reg ||= a.registration;
    code ||= a.icao_type;
    model ||= a === previous ? a.name : [a.manufacturer, a.type].filter(Boolean).join(" ");
  }
  if (replay) replay.aircraft = { hex, registration: reg, icao_type: code, name: model };
  const label = model ? `${model}${code ? ` (${code})` : ""}` : code;
  return [
    label || (lookup && !(replay && entry?.until === Infinity) ? t("Unknown model") : ""),
    reg || hex,
  ]
    .filter(Boolean)
    .join(" · ");
}
function draw() {
  if (playback) {
    renderFrame();
    return;
  }
  const focus = focusedPlane();
  focusRing.remove();
  $("nearby").hidden = !focus;
  let ordered = planes;
  if (focus) {
    focusRing.setLatLng(coords(focus)).addTo(map);
    const distance = (p) => map.distance(coords(focus), coords(p));
    const nearby = planes
      .filter(
        (p) => p.Hex !== focus.Hex && distance(p) <= focusRing.getRadius(),
      )
      .sort((a, b) => distance(a) - distance(b));
    const first = new Set([focus, ...nearby]);
    ordered = [...first, ...planes.filter((p) => !first.has(p))];
    $("nearby").textContent = t(
      "Nearby aircraft within 30 NM: {0}",
      nearby.length,
    );
  }
  markers.clearLayers();
  $("list").replaceChildren();
  $("air").textContent = `${t("Aircraft")} · ${planes.length}`;
  $("air").classList.toggle("active", !logs);
  $("log").classList.toggle("active", logs);
  // Keep the route anchored to the last observation without counting it as live.
  const missing = selected && !selectedIsLive();
  const inactive = Object.entries(lastState?.lastKnown || {}).filter(
    ([key,p]) => !planes.some(live => live.Hex === p.Hex || matchesTarget(key, live)) && p.Hex !== selected?.Hex,
  ).map(([,p]) => p).filter((p,i,all) => all.findIndex(other => other.Hex === p.Hex) === i);
  const pinned = new Set(inactive.map(p => p.Hex));
  if (selected) pinned.add(selected.Hex);
  const recent = (lastState?.recent || []).filter(p => !pinned.has(p.Hex));
  const visible = [...planes, ...inactive, ...recent];
  if (missing) visible.push(selected);
  for (const [index, p] of visible.entries()) {
    const active = p.Hex === selected?.Hex && p.At === selected.At,
      stale = index >= planes.length,
      color = active
        ? "#ffc45e"
        : trackedKey(p)
          ? "#62eb96"
          : p.Ground
            ? "#abb5c4"
            : "#5ce9ff";
    const icon = aircraftIcon(color, p);
    const label = stale
      ? [arrivalLabel(p), `${t("Last seen")} ${recordedTime(p.At)}`].filter(Boolean).join(" · ")
      : altitude(p);
    L.marker(coords(p), {
      icon,
      zIndexOffset: active ? 1000 : 0,
      opacity: stale ? 0.7 : 1,
    })
      .bindTooltip(nameOf(p) + " · " + label, {
        permanent: active,
        direction: "top",
        offset: [0, -10],
      })
      .on("click", () => choose(p, stale && trackedKey(p)))
      .addTo(markers);
  }
  for (const item of logs ? events : ordered) {
    const p = logs ? item.Plane : item,
      row = document.createElement("button");
    row.className = "row" + (selected?.Hex === p.Hex ? " chosen" : "");
    row.classList.toggle("tracked", !!trackedKey(p));
    row.innerHTML =
      '<span><b></b><small></small></span><span><strong style="display:inline;font:inherit"></strong><small></small></span>';
    row.querySelector("b").textContent = nameOf(p);
    row.querySelector("small").textContent = [p.Model, p.Reg || p.Hex].join(
      "  ",
    );
    row.querySelector("strong").textContent = logs
      ? eventLabel(item)
      : altitude(p);
    row.querySelector("span:last-child small").textContent = logs
      ? new Date(p.At).toLocaleString(locale, { hourCycle: "h23" })
      : p.Speed == null
        ? "—"
        : Math.round(p.Speed) + " kt";
    row.onclick = () => choose(p);
    $("list").append(row);
  }
  if (!$("list").children.length)
    $("list").textContent = logs
      ? t("No flight events yet")
      : t("Waiting for nearby aircraft…");
  $("card").hidden = !selected;
  showRoute(selected);
  drawPrediction();
  drawDestinationLine();
  renderTimes();
  if (selected) {
    const p = selected;
    $("callsign").textContent = nameOf(p);
    $("sheetAlt").textContent = altitude(p);
    $("sheetSpeed").textContent = `${p.Speed ?? "—"} kt`;
    $("detail").textContent =
      `${aircraftLabel(p, true)}\n${t("Altitude")} ${altitude(p)} · ${p.Speed ?? "—"} kt\n${t("Heading")} ${p.Track ?? "—"}°\n${p.Source}\n${missing ? t("Last seen") + " " + recordedTime(p.At) + "\n" + p.Lat.toFixed(4) + ", " + p.Lon.toFixed(4) : t("Updated") + " " + time(p.At)}`;
    $("follow").hidden = !p.Flight || config.Flights.includes(p.Flight);
    $("followAircraft").hidden = !/^[0-9a-f]{6}$/i.test(p.Hex) || config.Flights.includes(aircraftKey(p));
    if (missing) $("detail").prepend(t("Last measured values") + "\n");
    if (missing && arrivalLabel(p)) $("detail").prepend(arrivalLabel(p) + "\n");
  }
}
let routeFlight,
  routeExpiry = 0,
  routeController,
  referenceRoute,
  transition;
let mapDestination, lookup, departureSeen;
const dashboardZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
function renderTimes() {
  const p = selected;
  $("sheetETA").textContent =
    p?.Track != null ? `${Math.round(p.Track) % 360}°` : "";
  $("timing").hidden = !p || $("route").hidden;
  if ($("timing").hidden) return;
  const now = Date.now();
  const active = selectedIsLive() && now - Date.parse(p.At) < 60000;
  const airborne = p.Ground === false;
  const times =
    lookup?.expires > now && lookup.ground === p.Ground ? lookup.data : null;
  const format = (date) =>
    date
      ? new Date(date).toLocaleString(locale, {
          month: "2-digit",
          day: "2-digit",
          hour: "2-digit",
          minute: "2-digit",
          hourCycle: "h23",
        })
      : "—";
  const off =
    times?.actual_off || departureSeen || (!transition && times?.estimated_off);
  const offLabel = times?.actual_off
    ? "Actual takeoff"
    : departureSeen
      ? "Observed takeoff"
      : "Est. takeoff";
  const landed = transition && !transition.takeoff;
  let on = landed ? transition.at : times?.estimated_on;
  let onLabel = landed ? "Observed landing" : "Est. landing";
  const notes = [`${t("Local time")} (${dashboardZone})`];
  if (times) notes.push("FlightAware");
  if (
    !on &&
    (active || estimate?.routed) &&
    airborne &&
    mapDestination &&
    p.Speed >= 100
  ) {
    const hours = map.distance(coords(estimate || p), mapDestination) / 1852 / p.Speed;
    if (hours > 0.01 && hours < 24) {
      on = (estimate ? now : Date.parse(p.At)) + hours * 3600000;
      onLabel = "Rough ETA";
      notes.push(t("Direct distance / ground speed"));
    }
  }
  if (on && !landed)
    $("sheetETA").textContent =
      `${t("ETA")} ${new Date(on).toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" })}`;
  $("flightTimes").textContent =
    `${t(offLabel)}  ${format(off)}\n${t(onLabel)}  ${format(on)}`;
  $("timeNote").textContent = notes.join(" · ");
  $("lookupTimes").hidden =
    !lastState?.timesEnabled || !active || landed || p.Ground == null;
  $("lookupTimes").disabled = !!lookup?.pending;
}
$("lookupTimes").onclick = async () => {
  if (
    !selected ||
    !confirm(t("This FlightAware lookup may incur charges. Continue?"))
  )
    return;
  const p = selected;
  const request = { pending: true, ground: p.Ground };
  lookup = request;
  renderTimes();
  try {
    request.data = await api("times/" + p.Flight, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ Reg: p.Reg, Ground: p.Ground }),
    });
    request.expires = Date.now() + 300000;
    if (lookup === request && !request.data)
      toast(t("No matching flight times"));
  } catch {
    if (lookup === request) toast(t("Time lookup failed"));
  } finally {
    request.pending = false;
    if (lookup === request) renderTimes();
  }
};
// A break in the drawn trail can still belong to the same flight at cruise.
function cruiseGap(earlier, later, gap) {
  return (
    gap <= 30 * 60000 &&
    earlier.Ground === false &&
    later.Ground === false &&
    earlier.Alt >= 20000 &&
    later.Alt >= 20000 &&
    map.distance(coords(earlier), coords(later)) <= (gap / 3600000) * 750 * 1852
  );
}
function legTransition(points, plane) {
  let later = plane;
  for (let i = points.length - 1; i >= 0; i--) {
    const earlier = points[i];
    if (Date.parse(earlier.At) > Date.parse(plane.At)) continue;
    const gap = Date.parse(later.At) - Date.parse(earlier.At);
    if (
      (gap > 300000 && !cruiseGap(earlier, later, gap)) ||
      earlier.Flight !== plane.Flight ||
      earlier.Hex !== plane.Hex
    )
      break;
    if (earlier.Ground == null) continue;
    if (later.Ground != null && earlier.Ground !== later.Ground) {
      if (gap > 90000) break;
      return {
        takeoff: earlier.Ground,
        at: later.At,
        previous: earlier,
        point: coords(earlier.Ground ? earlier : later),
      };
    }
    later = earlier;
  }
  return null;
}
async function showRoute(plane, newLeg = false) {
  const flight = plane?.Flight;
  const key = plane && `${plane.Hex}:${flight}`;
  const changed = key !== routeFlight || newLeg;
  if (!changed && Date.now() < routeExpiry) return;
  routeController?.abort();
  routeController = null;
  if (changed) {
    predictedLayer.clearLayers();
    estimate = null;
    $("estimate").hidden = true;
    drawProgress(null, null);
    mapDestination = referenceRoute = null;
    routeCheck = null;
    drawDestinationLine();
  }
  if (key !== routeFlight) {
    firstSample = null;
    transition = lookup = departureSeen = null;
    $("verifyLinks").hidden = true;
  }
  routeFlight = key;
  routeExpiry = Date.now() + 900000;
  const box = $("route");
  box.hidden = !/^[A-Z]{3}[0-9][A-Z0-9]{0,4}$/.test(flight || "");
  if (box.hidden) return;
  const controller = (routeController = new AbortController());
  if (!referenceRoute && !routeCheck?.result?.Source)
    box.textContent = t("Looking up airports…");
  try {
    const route = await api("route/" + flight + "?coordinates=1&iata=1", {
      signal: controller.signal,
    });
    if (controller.signal.aborted) return;
    routeController = null;
    if (
      referenceRoute &&
      (!route?.origin?.position || !route?.destination?.position)
    ) {
      routeExpiry = Date.now() + 60000;
      return;
    }
    if (!route) {
      box.textContent = t("No airport information available");
      renderRoute();
      return;
    }
    referenceRoute = route;
    renderRoute();
  } catch {
    if (controller.signal.aborted) return;
    routeController = null;
    routeExpiry = Date.now() + 60000;
    if (referenceRoute || routeCheck?.result?.Source) return;
    box.textContent = t("Route unavailable. Retrying shortly.");
    renderRoute();
  }
}
let routeCheck;
function flightLinks(v) {
  const number = v.Number || v.Flight;
  const [year, month, day] = v.Date.split("-");
  const links = {
    Google:
      "https://www.google.com/search?q=" +
      encodeURIComponent(`${number} flight status ${v.Date} departure arrival`),
    FlightAware: `https://www.flightaware.com/live/flight/${v.Flight}`,
  };
  if (v.Number)
    links.FlightStats = `https://www.flightstats.com/v2/flight-tracker/${number.slice(0, 2)}/${number.slice(2)}?year=${year}&month=${month}&date=${day}`;
  if (v.Flight.startsWith("DAL"))
    links.Delta = "https://www.delta.com/flightstatus/search";
  return links;
}
function sourceLink(label, url) {
  const a = document.createElement("a");
  a.href = url;
  a.target = "_blank";
  a.rel = "noopener noreferrer";
  a.textContent = label + " ↗";
  return a;
}
function checkRequest(v, Action, extra = {}) {
  return api("route-check", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ ...v, Action, ...extra }),
  });
}
const sdkLegs = new Map();
function matchingSDK(fix, p, start) {
  const reg = value => (value || "").toUpperCase().replaceAll("-", "");
  return fix?.SDK?.ID && fix.SDK.callsign_icao === p.Flight && fix.Hex === p.Hex &&
    fix.Flight === p.Flight && (!p.Reg || reg(fix.Reg) === reg(p.Reg)) &&
    Date.parse(fix.At) >= Date.parse(start) - 60000 &&
    Math.abs(Date.parse(fix.At) - Date.parse(p.At)) < 900000;
}
async function loadSDK(state, p, points) {
  const {key, v} = state;
  const previous = sdkLegs.get(key);
  const saved = p.SDK ? p : points.findLast(a => a.SDK && Date.parse(a.At) <= Date.parse(p.At) && Date.parse(a.At) >= Date.parse(v.Start));
  let fix = matchingSDK(previous?.fix, p, v.Start) ? previous.fix : null;
  if (matchingSDK(saved, p, v.Start) && (!fix || Date.parse(saved.At) >= Date.parse(fix.At))) fix = saved;
  if (fix) {
    if (!previous && sdkLegs.size >= 128) sdkLegs.delete(sdkLegs.keys().next().value);
    sdkLegs.set(key, {fix});
    if (state.sdk !== fix.SDK) {
      state.sdk = fix.SDK;
      renderRoute();
    }
    return;
  }
  if (state.sdk) {
    state.sdk = null;
    renderRoute();
  }
  if (previous?.until > Date.now() || playback || !selectedIsLive() ||
      !p.Reg || Date.now()-Date.parse(p.At)>120000 || state.result?.Source === "Manual correction" ||
      (transition?.airport && transition?.departureAirport)) return;
  if (sdkLegs.size >= 128) sdkLegs.delete(sdkLegs.keys().next().value);
  sdkLegs.set(key, {until:Date.now()+120000});
  try {
    const row = await api(`sdk-route/${p.Hex}?flight=${encodeURIComponent(p.Flight)}`, {method:"POST"});
    if (routeCheck !== state || !matchingSDK(row, p, v.Start) || state.sdk) return;
    sdkLegs.set(key, {fix:row});
    state.sdk = row.SDK;
    renderRoute();
  } catch { /* Continue with the available reference route. */ }
}
async function checkFlight(points, p) {
  if ($("route").hidden || !p.Flight) return;
  let start = departureSeen;
  if (!start) {
    let prev = p;
    for (let i = points.length - 1; i >= 0; i--) {
      const a = points[i];
      if (Date.parse(a.At) > Date.parse(p.At)) continue;
      if (
        a.Flight !== p.Flight ||
        Date.parse(prev.At) - Date.parse(a.At) > 3600000 ||
        (prev.Ground && a.Ground === false)
      )
        break;
      prev = a;
    }
    start = prev.At;
  }
  const key = `${p.Hex}:${p.Flight}:${start}`;
  // The same aircraft can operate another leg under the same callsign.
  if (routeCheck && routeCheck.key !== key) showRoute(p, true);
  if (routeCheck?.key === key && routeCheck.until > Date.now()) {
    if (!routeCheck.pending) loadSDK(routeCheck, p, points);
    return;
  }
  const d = new Date(start);
  const date = new Date(d.getTime() - d.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 10);
  const v = {
    Flight: p.Flight,
    Hex: p.Hex,
    Start: start,
    Date: date,
    Number: "",
  };
  const state = (routeCheck ??= { key, v });
  state.pending = true;
  state.until = Date.now() + 900000;
  updateLinks();
  renderRoute();
  try {
    const result = await checkRequest(state.v, "lookup");
    if (routeCheck === state) {
      state.error = false;
      if (state.result?.Source && !result?.Source) {
        state.until = Date.now() + 60000;
        return;
      }
      if (
        state.result?.Source === "Manual correction" &&
        result?.Source !== "Manual correction"
      )
        return;
      state.result = result;
      renderRoute();
    }
  } catch {
    if (routeCheck === state) {
      state.until = Date.now() + 60000;
      state.error = true;
      renderRoute();
    }
  } finally {
    state.pending = false;
    if (routeCheck === state) loadSDK(state, p, points);
  }
}
function updateLinks() {
  if (!routeCheck) return;
  const v = routeCheck.v;
  const number = routeCheck.sdk?.callsign_iata || referenceRoute?.callsign_iata;
  v.Number = /^[A-Z0-9]{2}\d{1,4}$/.test(number)
    ? number
    : v.Flight.startsWith("DAL") && /^DAL\d{1,4}$/.test(v.Flight)
      ? "DL" + v.Flight.slice(3)
      : "";
  const links = flightLinks(v);
  $("verifyLinks").hidden = false;
  $("googleFlight").href = links.Google;
  $("statsFlight").hidden = !links.FlightStats;
  if (links.FlightStats) $("statsFlight").href = links.FlightStats;
}
let editingCheck;
function dialogLinks() {
  if (!$("flightDate").value) return;
  const links = flightLinks({ ...editingCheck.v, Date: $("flightDate").value });
  $("externalChecks").replaceChildren(
    ...Object.entries(links).map(([label, url]) => sourceLink(label, url)),
  );
}
$("flightDate").onchange = dialogLinks;
function showUsage(s) {
  $("braveKey").value = "";
  $("braveKey").placeholder = s.saved ? t("Key saved") : "";
  $("braveLimit").value = s.limit;
  $("braveUsage").textContent = `${t("Requests today")}: ${s.used}`;
  $("removeBrave").hidden = !s.saved;
}
$("editRoute").onclick = async () => {
  if (!routeCheck) return;
  editingCheck = routeCheck;
  const { v, result } = editingCheck;
  $("routeTitle").textContent = `${v.Flight} · ${v.Hex}`;
  $("flightDate").value = v.Date;
  dialogLinks();
  $("correctFrom").value =
    (result?.Source === "Manual correction" ? result.Origin?.iata_code : "") ||
    (transition?.takeoff ? transition.airport : transition?.departureAirport)
      ?.iata_code || editingCheck.sdk?.origin?.iata_code || result?.Origin?.iata_code ||
    "";
  $("correctTo").value =
    (result?.Source === "Manual correction" ? result.Destination?.iata_code : "") ||
    (!transition?.takeoff && transition?.airport?.iata_code) ||
    editingCheck.sdk?.destination?.iata_code || result?.Destination?.iata_code ||
    "";
  $("routeError").textContent = "";
  $("routeDialog").showModal();
  try {
    showUsage(await api("web-search"));
  } catch (e) {
    $("routeError").textContent = e.message;
  }
};
$("closeRoute").onclick = () => $("routeDialog").close();
async function applyCheck(action) {
  const state = editingCheck;
  if (!state || state !== routeCheck) return $("routeDialog").close();
  try {
    const v = { ...state.v, Date: $("flightDate").value };
    const result = await checkRequest(v, action, {
      Origin: $("correctFrom").value.toUpperCase(),
      Destination: $("correctTo").value.toUpperCase(),
    });
    if (state === routeCheck) {
      routeCheck = { ...state, v, result, error: false };
      renderRoute();
    }
    $("routeDialog").close();
  } catch (e) {
    $("routeError").textContent = t(e.message);
  }
}
$("correction").onsubmit = (e) => {
  e.preventDefault();
  applyCheck("save");
};
$("clearRoute").onclick = () => applyCheck("clear");
async function setSearch(Clear) {
  try {
    showUsage(
      await api("web-search", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          Clear,
          Limit: Number($("braveLimit").value),
          Key: $("braveKey").value.trim(),
        }),
      }),
    );
    await applyCheck("lookup");
  } catch (e) {
    $("routeError").textContent = t(e.message);
  }
}
$("braveForm").onsubmit = (e) => {
  e.preventDefault();
  setSearch(false);
};
$("removeBrave").onclick = () => setSearch(true);
function routePositionConflict(p, origin, destination) {
  if (!p || !origin?.position || !destination?.position) return false;
  const direct = map.distance(origin.position, destination.position);
  const via = map.distance(origin.position, coords(p)) + map.distance(coords(p), destination.position);
  // Allow terminal vectors and weather diversions before rejecting a reference leg.
  return via - direct > Math.max(300000, direct * 0.35);
}
function renderRoute() {
  updateLinks();
  const sdk = routeCheck?.sdk;
  const checked = sdk && routeCheck.result?.Source !== "Manual correction" ? {
    Source: "Flightradar24 · SDK",
    Origin: sdk.origin?.position ? sdk.origin : null,
    Destination: sdk.destination?.position ? sdk.destination : null,
  } : routeCheck?.result;
  if (!referenceRoute && !checked?.Source && !transition && routeController) return;
  if (
    !referenceRoute &&
    !transition &&
    !routeCheck
  )
    return;
  const box = $("route");
  let { origin, destination } = referenceRoute || {};
  let note = t("Reference route · ADSBDB");
  if (checked?.Source) {
    origin = checked.Origin;
    destination = checked.Destination;
    note =
      checked.Source === "Brave Search"
        ? `${t("Web estimate")} · Brave Search`
        : t(checked.Source);
  }
  if (transition && checked?.Source !== "Manual correction") {
    const { takeoff, airport, departureAirport, point } = transition;
    const observedFrom = takeoff ? airport : departureAirport;
    const observedTo = takeoff ? null : airport;
    const expected = takeoff ? origin : destination;
    const matches = expected?.position && map.distance(point, expected.position) <= 5000;
    // A single matched endpoint cannot establish the reverse flight.
    if (checked?.Source === "Flightradar24 · SDK" && !expected && airport) {
      origin = observedFrom ?? origin;
      destination = observedTo ?? destination;
    } else if (!matches || (observedFrom && observedTo)) {
      origin = observedFrom;
      destination = observedTo;
      note = t("Airport inferred from ground position");
    } else {
      origin = observedFrom ?? origin;
      destination = observedTo ?? destination;
      note = takeoff
        ? t("Departure matched · Destination estimated")
        : t("Arrival matched · Origin estimated");
    }
    if (!origin && !destination)
      note = t("No nearby airport matched the ground position.");
    else if (expected && !matches) note = t("Route conflicts with observed airport");
  }
  if (!referenceRoute && !transition && !checked?.Source)
    note = t("No airport information available");
  if (checked?.Source !== "Manual correction" &&
      !(transition?.departureAirport && transition?.airport) &&
      routePositionConflict(selected, origin, destination)) {
    origin = transition?.takeoff ? transition.airport : transition?.departureAirport;
    destination = transition?.takeoff ? null : transition?.airport;
    note = t("Reference route conflicts with aircraft position");
  }
  mapDestination = destination?.position;
  drawPrediction();
  drawProgress(origin, destination);
  drawDestinationLine();
  renderTimes();
  const code = (a) => a.iata_code || a.icao_code || "—";
  box.replaceChildren();
  for (const [label, a] of [
    [t("Origin"), origin],
    [t("Destination"), destination],
  ]) {
    if (!a) {
      const unknown = document.createElement("p");
      unknown.textContent = `${label} · ${t("Unconfirmed")}`;
      box.append(unknown);
      continue;
    }
    const button = document.createElement("button");
    button.innerHTML = "<b></b><small></small><span></span>";
    button.children[0].textContent = code(a);
    button.children[1].textContent = `${label} ↗`;
    button.children[2].textContent = a.name;
    button.disabled = !a.iata_code && !a.icao_code;
    button.title = t("View airport and nearby aircraft");
    button.onclick = () => visitAirport(code(a));
    box.append(button);
  }
  const credit = document.createElement("small");
  credit.textContent = checked?.Source === "Flightradar24 · SDK" && note !== checked.Source
    ? `${note} · ${checked.Source}` : note;
  box.append(credit);
  for (const url of checked?.Links || [])
    box.append(sourceLink(new URL(url).hostname, url));
  if (routeCheck?.error) box.append(t("Search unavailable"));
}
const groundMatches = new Map();
async function groundAirport(event) {
  if (!event) return null;
  const [lat, lon] = event.point;
  const path = `airport-near?lat=${lat}&lon=${lon}`;
  if (groundMatches.has(path)) return groundMatches.get(path);
  try {
    const result = await api(path);
    if (groundMatches.size >= 100) groundMatches.clear();
    groundMatches.set(path, result);
    return result;
  } catch {
    return null;
  }
}
// Only bridge long gaps for the displayed trail, never for event inference.
function sameCruise(a, b, gap) {
  if (!a.Flight || a.Flight !== b.Flight || a.Hex !== b.Hex ||
      a.Ground !== false || b.Ground !== false ||
      !(a.Alt >= 20000 && b.Alt >= 20000) || gap > 8 * 3600000) return false;
  const knots = map.distance(coords(a), coords(b)) / 1852 * 3600000 / gap;
  return knots >= 200 && knots <= 750;
}
function liveTrail(points, p) {
  const path = [p];
  for (let i = points.length - 1; i >= 0; i--) {
    const a = points[i], next = path.at(-1);
    const gap = Date.parse(next.At) - Date.parse(a.At);
    if (gap <= 0) continue;
    if (a.Hex !== p.Hex || (a.Flight && p.Flight && a.Flight !== p.Flight) ||
        (gap > 3600000 && !sameCruise(a, next, gap)) ||
        (a.Ground && next.Ground === false)) break;
    // Follow the current marker's copy of the world across the date line.
    const shift = 360 * Math.round((next.Lon - a.Lon) / 360);
    path.push(shift ? { ...a, Lon: a.Lon + shift } : a);
  }
  return path.reverse();
}
let trailKey;
async function historyLine() {
  const p = selected;
  const key = p && `${p.Hex}:${p.Flight}`;
  if (!p || key !== trailKey) {
    trail.setLatLngs([]);
    signalGaps.setLatLngs([]);
    trailKey = key;
  }
  if (!p) return;
  try {
    const points = await api(
      "history/" + p.Hex + (selectedIsLive() ? "" : "?days=all"),
    );
    if (selected !== p) return;
    const event = legTransition(points, p);
    const departure =
      event && !event.takeoff ? legTransition(points, event.previous) : event;
    if (event) {
      [event.airport, event.departureAirport] = await Promise.all([
        groundAirport(event),
        groundAirport(!event.takeoff && departure?.takeoff ? departure : null),
      ]);
      if (selected !== p) return;
    }
    transition = event;
    departureSeen = departure?.takeoff ? departure.at : null;
    const path = liveTrail(points, p);
    firstSample = path[0];
    checkFlight(points, p);
    renderTimes();
    renderRoute();
    const segments = [],
      gaps = [];
    let prev;
    for (const a of path) {
      if (splitTrack(prev, a, gaps)) segments.push([]);
      segments.at(-1).push(coords(a));
      prev = a;
    }
    trail.setLatLngs(segments);
    signalGaps.setLatLngs(gaps);
  } catch {
    toast(t("Could not load flight path"));
  }
}
$("scope").onchange = () => {
  $("importHex").hidden = $("importHex").disabled = $("scope").value !== "one";
};
$("parts").onchange = () => {
  const date = $("parts").files[0]?.name.match(/\d{4}\.\d{2}\.\d{2}/)?.[0];
  $("importDate").textContent = date
    ? `${t("Archive date")}: ${date.replaceAll(".", "-")} UTC`
    : "";
  $("importStatus").textContent = "";
  $("importProgress").hidden = true;
};
$("importForm").onsubmit = (e) => {
  e.preventDefault();
  const scope = $("scope").value,
    hex = scope === "one" ? $("importHex").value.toLowerCase() : "";
  if (scope === "tracked" && !config?.Flights?.length) {
    $("importStatus").textContent = t("No tracked callsigns");
    return;
  }
  const worker = new Worker("/import-worker.js");
  const busy = (value) => {
    for (const id of ["parts", "scope", "importSubmit", "importHex"])
      $(id).disabled = value;
    $("cancelImport").hidden = !value;
    if (!value) $("scope").onchange();
  };
  busy(true);
  $("importProgress").hidden = false;
  $("importProgress").value = 0;
  $("importStatus").textContent = t("Importing");
  $("cancelImport").onclick = () => {
    worker.postMessage("cancel");
    $("cancelImport").disabled = true;
  };
  function finish(status, saved) {
    worker.terminate();
    busy(false);
    $("cancelImport").disabled = false;
    if (!$("archive").open) toast(t(status));
    else if (saved) {
      $("historySource").value = "all";
      $("query").value = hex;
      searchRecordings();
    }
  }
  worker.onerror = () => {
    $("importStatus").textContent = t("Import failed");
    finish("Import failed", 0);
  };
  worker.onmessage = ({
    data: {
      percent,
      processed,
      saved,
      existing,
      invalid,
      status,
      date,
      detail,
    },
  }) => {
    if (date) $("importDate").textContent = `${t("Archive date")}: ${date} UTC`;
    $("importProgress").value = percent;
    $("importStatus").textContent =
      `${t(status || "Importing")} · ${percent}%\n${t("Processed")}: ${processed} · ${t("Saved aircraft")}: ${saved}\n${t("Already saved")}: ${existing} · ${t("Skipped")}: ${processed - saved - existing - invalid} · ${t("Invalid traces")}: ${invalid}` +
      (detail ? `\n${detail}` : "");
    if (status) finish(status, saved);
  };
  worker.postMessage({
    files: [...$("parts").files],
    scope,
    hex,
    flights: config?.Flights,
    areas: config?.Areas,
  });
};
$("historySource").onchange = searchRecordings;
async function searchRecordings() {
  const id = ++archiveRequest;
  const list = $("recordings");
  list.textContent = t("Looking up…");
  try {
    const source = $("historySource").value;
    const sources = source === "all" ? ["history", "imports"] : [source];
    const query = encodeURIComponent($("query").value.trim());
    const results = await Promise.allSettled(
      sources.map((key) => api(`${key}?q=${query}`)),
    );
    if (id !== archiveRequest) return;
    list.replaceChildren();
    const rows = [];
    results.forEach((result, i) => {
      if (result.status === "fulfilled") rows.push(...result.value);
      else {
        const error = document.createElement("p");
        error.textContent = `${t(sources[i] === "history" ? "Live recordings" : "Imported archives")}: ${t("Could not load flight path")}`;
        list.append(error);
      }
    });
    rows.sort((a, b) => Date.parse(b.At) - Date.parse(a.At));
    if (!rows.length && !list.childElementCount)
      list.textContent = t("No recorded positions");
    for (const p of rows) {
      const b = document.createElement("button");
      b.textContent = `${t(p.ArchiveID ? "Imported" : "Recorded")} · ${nameOf(p)} · ${aircraftLabel(p)} · ${recordedTime(p.At)}`;
      b.onclick = () => startReplay(p);
      list.append(b);
    }
  } catch {
    if (id === archiveRequest)
      list.textContent = t("Could not load flight path");
  }
}
let retention;
for (const action of ["backup", "restore"]) {
  const checkbox = $(action + "Credentials"), secret = $(action + "Secret");
  checkbox.checked = false;
  checkbox.onchange = () => {
    secret.hidden = !checkbox.checked;
    secret.required = checkbox.checked;
    secret.value = "";
    if (action === "backup") $("backupSecretHint").hidden = !checkbox.checked;
  };
}

function setupBackup() {
  const form = $("backupForm"), button = form.querySelector("button");
  const link = document.createElement("a"), status = $("backupStatus");
  const bar = $("backupProgress"), percent = $("backupPercent");
  const errors = {403: "Check BACKUP_ADMIN_TOKEN on the server and try again.", 409: "Backup already in progress", 507: "Insufficient server space"};
  // Only the original page has permission to trigger an automatic download.
  let autoToken, timer, generation = 0;
  function clear(message) {
    autoToken = null;
    $("backupLinks").hidden = bar.hidden = true;
    percent.textContent = "";
    link.removeAttribute("href");
    button.disabled = false;
    status.textContent = t(message);
  }
  const range = $("backupRange"), times = $("backupTimes");
  range.onchange = () => { times.disabled = times.hidden = !range.checked; };
  range.onchange();
  async function watch(token, start = false, bounds = "") {
    clearTimeout(timer);
    const current = ++generation;
    clear("Counting records… You can refresh or close this page.");
    button.disabled = true;
    bar.hidden = false;
    bar.removeAttribute("value");
    if (start) {
      autoToken = token;
      try {
        const include = $("backupCredentials").checked;
        const headers = include ? {Authorization: `Bearer ${$("backupSecret").value}`} : {};
        $("backupCredentials").checked = false;
        $("backupCredentials").onchange();
        const res = await fetch(`/api/backup?prepare=async&download=${token}${bounds}${include ? "&credentials=1" : ""}`, {method: "POST", headers, keepalive: true});
        if (generation !== current) return;
        if (!res.ok) {
          if (localStorage.backupToken === token) localStorage.removeItem("backupToken");
          return clear(errors[res.status] || "Backup failed. Please try again.");
        }
      } catch {
        // A lost acknowledgment can still mean that the server accepted the job.
      }
    }
    let missing = 0;
    async function poll() {
      if (generation !== current) return;
      try {
        const res = await fetch(`/api/backup/progress?download=${token}`, {cache: "no-store"});
        const job = res.status === 204 ? null : await res.json();
        if (generation !== current) return;
        if (!job || job.error) {
          if (!job && ++missing < 3) {
            timer = setTimeout(poll, 1000);
            return;
          }
          if (localStorage.backupToken === token) localStorage.removeItem("backupToken");
          return clear(job ? errors[job.error] || "Backup failed. Please try again." : "Backup expired or replaced.");
        }
        missing = 0;
        if (job.url) {
          link.href = job.url;
          link.download = job.name;
          $("backupLinks").hidden = false;
          button.disabled = false;
          bar.value = 100;
          percent.textContent = "100%";
          status.textContent = t("Backup ready to download.");
          if (autoToken === token) {
            autoToken = null;
            link.click();
            if (!$("archive").open) toast(status.textContent);
          }
          timer = setTimeout(poll, 30000);
          return;
        }
        const {written, total, estimatedBytes} = job;
        const estimate = estimatedBytes ? `${t("Estimated size")}: ${(estimatedBytes / 1024 ** 3).toFixed(2)} GiB` : "";
        percent.textContent = estimate;
        if (total) {
          status.textContent = t("Preparing backup… You can refresh or close this page.");
          bar.value = Math.min(99, Math.floor(100 * written / total));
          percent.textContent = `${bar.value}% · ${written.toLocaleString()} / ${total.toLocaleString()} · ${estimate}`;
        }
      } catch {
        if (generation !== current) return;
        status.textContent = t("Reconnecting to backup…");
      }
      timer = setTimeout(poll, 1000);
    }
    poll();
  }
  form.onsubmit = (e) => {
    e.preventDefault();
    if (button.disabled) return;
    let bounds = "";
    if (range.checked) {
      const start = new Date($("backupStart").value), end = new Date($("backupEnd").value);
      if (!(end > start)) {
        status.textContent = t("End must be after start.");
        return;
      }
      bounds = "&" + new URLSearchParams({start: start.toISOString(), end: end.toISOString()});
    }
    const token = Array.from(crypto.getRandomValues(new Uint8Array(16)),
      b => b.toString(16).padStart(2, "0")).join("");
    localStorage.backupToken = token;
    watch(token, true, bounds);
  };
  $("downloadReadyBackup").onclick = () => link.click();
  window.addEventListener("storage", e => {
    if (e.key === "backupToken" && e.newValue) watch(e.newValue);
  });
  if (localStorage.backupToken) watch(localStorage.backupToken);
}
setupBackup();

$("restoreForm").onsubmit = (e) => {
  e.preventDefault();
  const form = e.currentTarget, status = $("restoreStatus");
  const params = new URLSearchParams(new FormData(form));
  const file = $("restoreFile").files[0];
  if (!params.has("include")) {
    status.textContent = t("Select data to restore");
    return;
  }
  const settings = params.getAll("include").includes("settings");
  if (params.get("mode") === "replace" && !confirm(t("Delete selected data and replace it with this backup? Replacing events also clears pending alerts."))) return;
  if (settings && !confirm(t("Overwrite shared settings? Shorter retention may delete history at cleanup."))) return;
  const req = new XMLHttpRequest();
  req.open("POST", `/api/restore?${params}`);
  const credentials = params.getAll("include").includes("credentials");
  if (credentials) {
    if (!confirm(t("Overwrite saved API keys and notification credentials?"))) return;
    req.setRequestHeader("Authorization", `Bearer ${$("restoreSecret").value}`);
    $("restoreSecret").value = "";
  }
  req.setRequestHeader("Content-Type", "application/zip");
  req.responseType = "json";
  const bar = $("restoreProgress"), notice = $("restoreNotice");
  const id = Array.from(crypto.getRandomValues(new Uint8Array(16)),
    b => b.toString(16).padStart(2, "0")).join("");
  req.setRequestHeader("X-Restore-ID", id);
  const phases = {
    preparing: "Preparing restore…", settings: "Backup settings", metadata: "Aircraft and route data",
    positions: "Recorded positions", events: "Flight events", daily_traces: "Imported archives",
    weather_history: "Weather history", radar_tiles: "Radar tiles",
    credentials: "Saved credentials", finalizing: "Finalizing restore…",
  };
  const controller = new AbortController();
  let timer;
  async function pollRestore() {
    try {
      const response = await fetch("/api/restore/progress", {
        headers: {"X-Restore-ID": id}, cache: "no-store", signal: controller.signal,
      });
      if (response.status === 200) {
        const {phase, read, total} = await response.json();
        if (controller.signal.aborted) return;
        const label = t(phases[phase] || "Restoring backup…");
        if (total && phase !== "preparing") {
          bar.value = Math.min(99, Math.floor(read * 100 / total));
          status.textContent = `${label} · ${bar.value}%`;
        } else {
          bar.removeAttribute("value");
          status.textContent = label;
        }
      }
    } catch {
      // The restore request itself reports success or failure.
    }
    if (!controller.signal.aborted) timer = setTimeout(pollRestore, 750);
  }
  req.upload.onprogress = (event) => {
    if (!event.lengthComputable || !event.total) return;
    bar.value = Math.floor(100 * event.loaded / event.total);
    status.textContent = `${t("Uploading backup…")} ${bar.value}%`;
  };
  req.upload.onload = () => {
    bar.removeAttribute("value");
    status.textContent = t("Preparing restore…");
    pollRestore();
  };
  req.onloadend = () => {
    clearTimeout(timer);
    controller.abort();
    notice.hidden = true;
    for (const el of form.elements) el.disabled = false;
    if (req.status !== 200 || !req.response) {
      bar.hidden = true;
      const errors = {403: "Check BACKUP_ADMIN_TOKEN on the server and try again.", 409: "Backup already in progress", 507: "Insufficient server space"};
      status.textContent = t(errors[req.status] || "Import failed");
      return;
    }
    const { Imported, Skipped } = req.response;
    form.reset();
    bar.value = 100;
    status.textContent = `100% · ${t("Imported")}: ${Imported} · ${t("Skipped")}: ${Skipped}`;
    $("restoreCredentials").onchange();
    if (settings || credentials) {
      alert(status.textContent);
      location.reload();
    }
  };
  for (const el of form.elements) el.disabled = true;
  bar.hidden = notice.hidden = false;
  bar.value = 0;
  status.textContent = `${t("Uploading backup…")} 0%`;
  req.send(file);
};
$("retentionForm").onsubmit = async (e) => {
  e.preventDefault();
  if (!retention) return;
  const next = Object.fromEntries(
    [...new FormData(e.target)].map(([k, v]) => [k, Number(v)]),
  );
  if (
    Object.keys(next).some(
      (k) => (next[k] || Infinity) < (retention[k] || Infinity),
    ) &&
    !confirm(
      t("Shorten retention and permanently delete expired records at cleanup?"),
    )
  )
    return;
  $("saveRetention").disabled = true;
  try {
    retention = await api("retention", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(next),
    });
    $("retentionStatus").textContent = t("Retention saved");
    searchRecordings();
  } catch {
    $("retentionStatus").textContent = t("Retention unavailable");
  } finally {
    $("saveRetention").disabled = false;
  }
};
$("historyButton").onclick = async () => {
  $("archive").showModal();
  searchRecordings();
  retention = null;
  $("saveRetention").disabled = true;
  $("retentionStatus").textContent = "";
  try {
    retention = await api("retention");
    for (const [k, v] of Object.entries(retention))
      $("retentionForm").elements[k].value = v;
    $("saveRetention").disabled = false;
  } catch {
    $("retentionStatus").textContent = t("Retention unavailable");
  }
};
$("historySearch").onsubmit = (e) => {
  e.preventDefault();
  searchRecordings();
};
$("closeArchive").onclick = () => $("archive").close();
$("archive").onclose = () => {
  archiveRequest++;
};
$("replaySelected").onclick = () => startReplay(selected);
async function replayAirport(name, marker, summary, at) {
  const id = ++archiveRequest;
  const start = Date.parse(summary.end) - summary.hours * 3600000;
  const index = at ? Math.max(0, Math.floor((Date.parse(at) - start) / 10000) - 12) : 0;
  const hour = Math.min(summary.hours - 1, Math.floor(index / 360));
  toast(t("Loading replay…"));
  try {
    const data = await airportHour(name, start, hour);
    if (id !== archiveRequest || !marker.isPopupOpen()) return;
    marker.closePopup();
    beginReplay({...data, start, name, hour, hours: summary.hours}, summary.hours * 360 + 1);
    home(data.area);
    $("seek").value = index;
    $("seek").title = `${recordedTime(start)} – ${recordedTime(summary.end)}`;
    $("play").click();
  } catch (err) {
    console.error(err);
    toast(t("Could not load flight path"));
  }
}
async function airportHour(name, start, hour, signal) {
  const from = new Date(start + hour * 3600000).toISOString();
  const data = await api(`airports/${encodeURIComponent(name)}/replay?start=${from}`, {signal});
  for (const p of data.points) p.time = Date.parse(p.At);
  return data;
}
$("clearReplayPlane").onclick = () => {
  playback.detailHex = null;
  renderFrame();
};
function showReplayPlane(p) {
  $("replayPlane").hidden = !p;
  if (!p) return;
  $("replayPlaneInfo").textContent = [
    [...new Set([nameOf(p), p.Reg, p.Hex, p.Model].filter(Boolean))].join(" · "),
    `${t("Altitude")} ${altitude(p)} · ${p.Speed ?? "—"} kt · ${t("Heading")} ${p.Track ?? "—"}°`,
    `${recordedTime(p.At)} · ${p.Lat.toFixed(4)}, ${p.Lon.toFixed(4)}`,
  ].join("\n");
}
function renderAreaFrame(i) {
  const {area, name, points, start} = playback;
  const time = start + i * 10000;
  const hour = Math.min(playback.hours - 1, Math.floor(i / 360));
  $("play").textContent = t(playback.timer ? "Pause" : "Play");
  map.fire("weatherframe", {time, position: coords(area)});
  if (playback.request && playback.request.hour !== hour) {
    playback.request.abort();
    playback.request = null;
  }
  if (hour !== playback.hour) {
    if (playback.request) return;
    const request = new AbortController();
    request.hour = hour;
    playback.request = request;
    markers.clearLayers();
    playback.areaMarkers?.clear();
    showReplayPlane(null);
    $("frameInfo").textContent = `${name} · ${recordedTime(time)} · ${t("Loading replay…")}`;
    airportHour(name, start, hour, request.signal).then(data => {
      if (playback?.request !== request) return;
      Object.assign(playback, {points: data.points, hour, request: null});
      renderFrame();
    }).catch(() => {
      if (playback?.request !== request) return;
      clearInterval(playback.timer);
      playback.timer = playback.request = null;
      $("play").textContent = t("Play");
      $("frameInfo").textContent = t("Could not load flight path");
    });
    return;
  }
  const visible = new Map();
  for (const p of points) {
    if (p.time > time) break;
    if (p.time > time - 60000) visible.set(p.Hex, p);
  }
  // Keep marker elements stable across frames so clicks survive fast playback.
  const layer = playback.areaMarkers ??= new Map();
  for (const [hex, marker] of layer) {
    if (visible.has(hex)) continue;
    markers.removeLayer(marker);
    layer.delete(hex);
  }
  const detail = visible.get(playback.detailHex);
  showReplayPlane(detail);
  if (!detail) playback.detailHex = null;
  for (const [hex, p] of visible) {
    let marker = layer.get(hex);
    const active = p === detail;
    if (marker && marker.sample === p && marker.active === active) continue;
    const icon = aircraftIcon(active ? "#61ead7" : "#ffc45e", p, active ? 32 : 26);
    if (!marker) {
      marker = L.marker(coords(p), {icon, title: nameOf(p)})
        .bindTooltip(document.createElement("span"))
        .on("click", () => {
          playback.detailHex = hex;
          renderFrame();
        }).addTo(markers);
      layer.set(hex, marker);
    } else {
      marker.setLatLng(coords(p)).setIcon(icon);
    }
    marker.sample = p;
    marker.active = active;
    marker.setZIndexOffset(active ? 1000 : 0);
    const label = marker.getTooltip().getContent();
    label.textContent = `${nameOf(p)} · ${altitude(p)} · ${p.Speed ?? "—"} kt`;
  }
  $("frameInfo").textContent = `${name} · ${recordedTime(time)} · ${playback.hours} h\n${t("Aircraft in area")}: ${visible.size}`;
}
function beginReplay(state, count) {
  const previous = playback?.previous || {selected, following, center: map.getCenter(), zoom: map.getZoom()};
  if (playback) stopReplay();
  playback = {...state, previous, timer: null};
  selected = null;
  following = "";
  syncFocus();
  showRoute(null);
  markers.clearLayers();
  predictedLayer.clearLayers();
  trail.setLatLngs([]);
  signalGaps.setLatLngs([]);
  focusRing.remove();
  destinationLine.setLatLngs([]);
  $("card").hidden = true;
  $("playback").hidden = false;
  $("seek").max = count - 1;
  $("seek").value = 0;
  $("play").disabled = count === 1;
}
async function startReplay(p) {
  const id = ++archiveRequest;
  try {
    const points = (
      await api(
        p.ArchiveID ? `imports/${p.ArchiveID}` : `history/${p.Hex}?days=all`,
      )
    ).filter((a) => (!p.ArchiveID && !p.Flight) || a.Flight === p.Flight);
    if (id !== archiveRequest) return;
    if (!points.length) {
      if ($("archive").open)
        $("recordings").textContent = t("No recorded positions");
      else toast(t("No recorded positions"));
      return;
    }
    $("archive").close();
    beginReplay({points}, points.length);
    const segments = [],
      gaps = [];
    for (const [i, a] of points.entries()) {
      const prev = points[i - 1];
      if (splitTrack(prev, a, gaps)) segments.push({ start: i, path: [] });
      segments.at(-1).path.push(coords(a));
    }
    playback.segments = segments;
    signalGaps.setLatLngs(gaps);
    remainingTrack.addTo(map);
    map.fitBounds(L.latLngBounds(points.map(coords)), {
      paddingTopLeft: [30, 70],
      paddingBottomRight: [30, 150],
      maxZoom: 12,
      animate: false,
    });
    playback.marker = L.marker(coords(points[0]), {
      icon: aircraftIcon("#ffc45e", points[0], 32),
      zIndexOffset: 1000,
    }).addTo(markers);
    renderFrame();
  } catch (e) {
    console.error(e);
    toast(t("Could not load flight path"));
  }
}
function renderFrame() {
  if (playback.area) return renderAreaFrame(Number($("seek").value));
  const i = Number($("seek").value),
    p = playback.points[i];
  // Both paths include the current sample. Keep gaps as separate segments.
  const flown = [],
    remaining = [];
  for (const { start, path } of playback.segments) {
    const offset = i - start;
    if (offset >= 0) flown.push(path.slice(0, offset + 1));
    if (offset < path.length) remaining.push(path.slice(Math.max(0, offset)));
  }
  trail.setLatLngs(flown);
  remainingTrack.setLatLngs(remaining);
  const position = flown.at(-1).at(-1);
  map.fire('weatherframe', { time: Date.parse(p.At), position });
  playback.marker.setLatLng(position);
  const kind = aircraftKind(p, playback);
  const marker = playback.marker.getElement();
  if (!marker.classList.contains(kind)) playback.marker.setIcon(aircraftIcon("#ffc45e", p, 32, kind));
  else if (kind !== "balloon") marker.firstChild.style.transform = `rotate(${Number(p.Track) || 0}deg)`;
  $("frameInfo").textContent =
    `${t("History")} · ${nameOf(p)} · ${recordedTime(p.At)}\n${aircraftLabel(p, true, playback)}\n${altitude(p)} · ${p.Speed ?? "—"} kt · ${i + 1}/${playback.points.length}`;
  $("play").textContent = t(playback.timer ? "Pause" : "Play");
  const bottom = Math.min(map.getSize().y / 2, $("playback").offsetHeight + 48);
  map.panInside(position, {
    paddingTopLeft: [24, 80],
    paddingBottomRight: [24, bottom],
    animate: false,
  });
}
function pauseReplay() {
  clearInterval(playback.timer);
  playback.timer = null;
  renderFrame();
}
$("seek").oninput = pauseReplay;
$("play").onclick = () => {
  if (playback.timer) return pauseReplay();
  if ($("seek").value === $("seek").max) $("seek").value = 0;
  startReplayTimer();
  renderFrame();
};
$("replaySpeed").onchange = () => {
  if (playback?.timer) startReplayTimer();
};
function startReplayTimer() {
  clearInterval(playback.timer);
  playback.timer = setInterval(() => {
    if (playback.request) return;
    $("seek").stepUp();
    if ($("seek").value === $("seek").max) pauseReplay();
    else renderFrame();
  }, 250 / Number($("replaySpeed").value));
}
function stopReplay() {
  showReplayPlane(null);
  playback.request?.abort();
  $("seek").removeAttribute("title");
  clearInterval(playback.timer);
  remainingTrack.remove().setLatLngs([]);
  signalGaps.setLatLngs([]);
  playback = null;
  $("playback").hidden = true;
  map.fire('weatherstop');
  markers.clearLayers();
  trail.setLatLngs([]);
}
$("exitReplay").onclick = () => {
  const { selected: p, following: f, center, zoom } = playback.previous;
  stopReplay();
  map.setView(center, zoom, { animate: false });
  if (f && config.Flights.includes(f)) focusFlight(f);
  else choose(planes.find((a) => a.Hex === p?.Hex) ?? p);
};
const handle = $("sheetHandle"),
  card = $("card");
let stage = 0,
  swiped = false,
  drag;
function snapSheet(next) {
  stage = Math.max(0, Math.min(2, next));
  card.dataset.stage = stage;
  card.parentElement.style.removeProperty("--drag");
  $("sheetBody").scrollTop = 0;
  drag = null;
}
handle.onpointerdown = (e) => {
  if (!e.isPrimary || e.button !== 0) return;
  handle.setPointerCapture(e.pointerId);
  swiped = false;
  drag = { id: e.pointerId, y: e.clientY, height: card.offsetHeight };
};
handle.onpointermove = (e) => {
  if (drag?.id !== e.pointerId) return;
  const delta = drag.y - e.clientY;
  if (Math.abs(delta) > 6)
    card.parentElement.style.setProperty(
      "--drag",
      `${Math.max(130, drag.height + delta)}px`,
    );
};
handle.onpointerup = (e) => {
  if (drag?.id !== e.pointerId) return;
  const delta = drag.y - e.clientY;
  swiped = Math.abs(delta) >= 8;
  snapSheet(swiped ? stage + Math.sign(delta) : stage);
};
handle.onlostpointercapture = () => {
  if (drag) snapSheet(stage);
};
handle.onclick = (e) => {
  if (!swiped || e.detail === 0) snapSheet((stage + 1) % 3);
};
$("moreFlight").onclick = () => snapSheet(2);
map.on("click", () => {
  if (stage && !card.hidden) snapSheet(0);
});
{
  const grip = $("panelGrip"), main = grip.parentElement;
  let height = 50, previous = 50, drag, moved;
  function resize(percent) {
    height = Math.max(0, Math.min(85, percent));
    main.style.setProperty("--panel-height", `${height}%`);
    grip.setAttribute("aria-expanded", String(height > 0));
  }
  grip.onpointerdown = e => {
    if (e.button !== 0 || drag) return;
    grip.setPointerCapture(e.pointerId);
    drag = { id: e.pointerId, y: e.clientY, height };
    moved = false;
    if (height) previous = height;
  };
  grip.onpointermove = e => {
    if (drag?.id !== e.pointerId) return;
    const dy = drag.y - e.clientY;
    if (!moved && Math.abs(dy) < 5) return;
    moved = true;
    resize(drag.height + dy * 100 / main.clientHeight);
  };
  grip.onlostpointercapture = e => {
    if (drag?.id !== e.pointerId) return;
    if (moved && height * main.clientHeight / 100 < 64) resize(0);
    drag = null;
  };
  grip.onclick = e => {
    if (e.detail && moved) return;
    if (height) previous = height;
    resize(height ? 0 : previous);
  };
}
// Leaflet only watches window resizes. The sheet changes the map's own height.
new ResizeObserver(() => {
  map.invalidateSize({ animate: false, debounceMoveend: true });
  if (!cameraPaused && selected && !card.hidden && handle.offsetWidth)
    map.panTo(coords(estimate || selected), { animate: false });
}).observe($("map"));
function choose(p, follow = false) {
  if (!p || p.Hex !== selected?.Hex || card.hidden) snapSheet(0);
  archiveRequest++;
  if (playback) stopReplay();
  following = typeof follow === "string" ? follow : follow ? p.Flight : "";
  cameraPaused = false;
  selected = p;
  if (p) map.panTo(coords(p), { animate: false });
  draw();
  historyLine();
  if (lastState) renderMonitors(lastState);
  syncFocus();
}
$("home").onclick = () => {
  choose(null);
  home();
};
$("close").onclick = () => choose(null);
$("air").onclick = () => {
  if (playback) choose(null);
  logs = false;
  draw();
};
$("log").onclick = () => {
  if (playback) choose(null);
  logs = true;
  draw();
};
function eventLabel(e) {
  return e.Recovered
    ? t("Landing detected after signal gap")
    : apiLabel(e.Kind);
}
let channels = [];
function renderHooks() {
  const c = $("hookChannel").value,
    telegram = c === "telegram",
    enabled = channels.includes(c);
  $("hookState").textContent = channels.length
    ? `${t("Enabled channels")}: ${channels.join(", ")}`
    : t("No channels enabled");
  $("hookSecret").value = $("hookChat").value = "";
  $("hookPrompt").textContent = telegram
    ? t("Bot token")
    : t("Incoming webhook URL");
  $("chatLabel").hidden = $("hookChat").disabled = !telegram;
  $("hookTest").disabled = $("hookRemove").disabled = !enabled;
}
$("hookSettings").onclick = async () => {
  $("hookResult").textContent = "";
  $("hookDialog").showModal();
  try {
    channels = await api("hooks");
    renderHooks();
  } catch (e) {
    $("hookResult").textContent = e.message;
  }
};
$("hookChannel").onchange = () => {
  $("hookResult").textContent = "";
  renderHooks();
};
$("closeHooks").onclick = () => $("hookDialog").close();
$("hookDialog").onclose = () => {
  $("hookSecret").value = $("hookChat").value = "";
};
async function changeHook(Action) {
  const c = $("hookChannel").value;
  const input =
    Action === "save"
      ? {
          Action,
          Secret: $("hookSecret").value.trim(),
          Chat: c === "telegram" ? $("hookChat").value.trim() : "",
        }
      : { Action };
  $("hookResult").textContent = t("Looking up…");
  for (const b of $("hookForm").querySelectorAll("button,select"))
    b.disabled = true;
  try {
    await api("hooks/" + c, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(input),
    });
    channels = await api("hooks");
    $("hookResult").textContent = t(
      Action === "test"
        ? "Test sent"
        : Action === "remove"
          ? "Channel removed"
          : "Channel enabled",
    );
  } catch (e) {
    $("hookResult").textContent = t(e.message);
  } finally {
    for (const b of $("hookForm").querySelectorAll("button,select"))
      b.disabled = false;
    renderHooks();
  }
}
$("hookForm").onsubmit = (e) => {
  e.preventDefault();
  changeHook("save");
};
$("hookTest").onclick = () => changeHook("test");
$("hookRemove").onclick = () => changeHook("remove");
let notify =
  localStorage.notify === "yes" &&
  window.Notification?.permission === "granted";
function notifyLabel() {
  $("notify").textContent = notify ? t("Disable alerts") : t("Enable alerts");
}
notifyLabel();
$("notify").onclick = async () => {
  if (
    !notify &&
    (!window.Notification ||
      (await Notification.requestPermission()) !== "granted")
  )
    return toast(t("Allow notifications on HTTPS or localhost."));
  notify = !notify;
  localStorage.notify = notify ? "yes" : "no";
  notifyLabel();
  if (notify)
    toast(
      t(
        "Alerts cover tracked callsigns, or all monitored areas when no callsigns are tracked.",
      ),
    );
};
function alertEvents() {
  for (const e of events.slice().reverse()) {
    const p = e.Plane;
    if (lastID == null || e.ID <= lastID || !notify) continue;
    if (
      config.Flights.length
        ? !trackedKey(p)
        : !config.Areas.some(
            (a) => map.distance(coords(p), coords(a)) <= a.Radius * 1852,
          )
    )
      continue;
    const text = `${nameOf(p)} · ${eventLabel(e)} ${time(p.At)}`;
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
    const data = await api("state?tab=" + focusTab);
    if (id !== version) return;
    const c = data.config;
    const firstConfig = !config;
    const changed = JSON.stringify(config?.Areas) !== JSON.stringify(c.Areas);
    if (firstConfig && c.Flights.length === 1) {
      following = c.Flights[0];
      // Keep the saved view until the user explicitly resumes following.
      if (mapView) cameraPaused = true;
    }
    if (following && (!c.Flights.includes(following) || c.Paused?.includes(following))) {
      following = "";
      selected = null;
    }
    config = c;
    planes = data.planes.sort(
      (a, b) =>
        Number(!!trackedKey(b,c)) - Number(!!trackedKey(a,c)),
    );
    events = data.events;
    if (changed) {
      drawAreas();
      if (!playback && (!firstConfig || !mapView)) home();
    }
    lastState = data;
    if (location.hash === "#polling-sdk" && !$('pollDialog').open) openSDKSettings();
    renderStatus(data);
    if (playback) {
      alertEvents();
      return;
    }
    const target = following && planes.find((p) => matchesTarget(following,p));
    if (target) {
      planes = [target, ...planes.filter((p) => p !== target)];
      selected = target;
      if (!cameraPaused) map.panTo(coords(target));
    } else if (following && data.lastKnown?.[following]) {
      const last = data.lastKnown[following];
      if (!selected || selected.Hex !== last.Hex || selected.At !== last.At) {
        selected = last;
        if (!cameraPaused) map.panTo(coords(last), { animate: false });
      }
    }
    if (selected && !following)
      selected = planes.find((p) => p.Hex === selected.Hex) ?? selected;
    alertEvents();
    draw();
    syncFocus(true);
    historyLine();
  } catch (e) {
    $("clock").textContent = t("Connection error");
    console.error(e);
  }
}
let lastState;
function renderStatus(data) {
  if ($("pollDialog").open) updateUsage();
  $("clock").textContent = data.sources
    ? `${t("Updated")} ${time(data.updated)}`
    : t("Collecting…");
  $("sources").textContent = Object.entries(data.sources || {})
    .map(([k, v]) => {
      const status = apiLabels[v] ?? v;
      if (data.retryAt?.[k]) {
        const label = t(
          status === "Partial data · Rate limited" ? status : "Rate limited",
        );
        return `${k} · ${label} (429)\n${t("Next check after {0}", new Date(data.retryAt[k]).toLocaleString(locale))}`;
      }
      const seconds = {
        "adsb.lol": data.polling.adsb,
        "Airplanes.live": data.polling.airplanes,
        "ADS-B Exchange": data.polling.exchange,
        Flightradar24: data.polling.fr24,
        "FR24 unofficial": data.polling.sdk?.mode === "area" ? data.polling.sdk.area || data.polling.sdk.interval : data.polling.sdk?.interval,
        "adsb.fi": data.polling.fi,
      }[k];
      const rule = data.rules?.[k];
      const interval = rule?.mode === "area" && rule.area ? rule.area : seconds;
      return `${k} · ${t(status)}${interval && status !== "Disabled" ? ` · ${interval}s` : ""}`;
    })
    .join("\n");
  const sky = data.openSky;
  const balance =
    sky.remaining == null
      ? ""
      : ` · ${t("{0} credits left", sky.remaining.toLocaleString(locale))}`;
  const summary = `OpenSky · ${t(sky.status)} · ${data.polling.opensky}s${balance}`;
  $("sources").textContent += "\n" + summary;
  $("fiSettings").hidden =
    data.polling.fi !== 0 || data.rules?.["adsb.fi"]?.mode === "disabled";
  const next = new Date(sky.next);
  $("skyStatus").textContent =
    summary +
    (next > new Date()
      ? "\n" + t("Next check after {0}", next.toLocaleString(locale))
      : "");
  $("skyConfig").textContent = data.skySaved
    ? data.skyEnv
      ? t("Saved. Clearing this key restores the environment key.")
      : t("Saved. Clearing these credentials disables OpenSky.")
    : data.skyEnv
      ? t("Using the environment key. A saved key takes priority.")
      : t("No API key configured");
  $("removeSky").hidden = !data.skySaved;
  $("adsbStatus").textContent = data.adsbSaved
    ? data.adsbEnv
      ? t("Saved. Clearing this key restores the environment key.")
      : t("Saved. Clearing this key restores anonymous access.")
    : data.adsbEnv
      ? t("Using the environment key. A saved key takes priority.")
      : t("No API key configured");
  $("removeAdsb").hidden = !data.adsbSaved;
  $("keyStatus").textContent = data.keySaved
    ? data.keyEnv
      ? t("Saved. Clearing this key restores the environment key.")
      : t("Saved. Clearing this key disables Airplanes.live.")
    : data.keyEnv
      ? t("Using the environment key. A saved key takes priority.")
      : t("No API key configured");
  $("removeKey").hidden = !data.keySaved;
  $("exchangeStatus").textContent = data.exchangeSaved
    ? data.exchangeEnv
      ? t("Saved. Clearing this key restores the environment key.")
      : t("Saved. Clearing this key disables ADS-B Exchange.")
    : data.exchangeEnv
      ? t("Using the environment key. A saved key takes priority.")
      : t("No API key configured");
  $("removeExchange").hidden = !data.exchangeSaved;
  $("removeFR24").hidden = !data.fr24Saved;
  $("fr24Status").textContent = data.fr24Saved
    ? data.fr24Env
      ? t("Saved. Clearing this key restores the environment key.")
      : t("Saved. Clearing this key disables Flightradar24.")
    : data.fr24Env
      ? t("Using the environment key. A saved key takes priority.")
      : t("No API key configured");
  renderMonitors(data);
}
function renderMonitors(data) {
  function button(text, click, title = text) {
    const b = document.createElement("button");
    b.textContent = text;
    b.title = title;
    b.setAttribute("aria-label", title);
    b.onclick = click;
    return b;
  }
  const row = (...buttons) => {
    const el = document.createElement("div");
    el.className = "monitorRow";
    el.append(...buttons);
    return el;
  };
  $("watch").hidden = !config.Flights.length;
  $("watch").replaceChildren(
    ...config.Flights.map((f) => {
      const paused = config.Paused ?? [];
      const inactive = paused.includes(f);
      const remaining = paused.filter((v) => v !== f);
      const action = t(inactive ? "Resume" : "Pause");
      const found = planes.find(p => matchesTarget(f,p));
      const last = data.lastKnown?.[f];
      const transition = data.events.find((e) => matchesTarget(f,e.Plane) && e.Plane.Hex === last?.Hex);
      const landed = transition?.Kind === "降落" && Date.parse(transition.Plane.At) >= Date.parse(last.At) - 30 * 60000 &&
        (last.Ground === true || Date.parse(transition.Plane.At) >= Date.parse(last.At));
      let label = found ? t("Tracking") : t("Waiting for signal");
      if (!found && last) {
        const state = data.arrivals?.[f] || (last.Ground ? "Last seen" : "Signal lost");
        label = `${t(state)} · ${recordedTime(last.At)}`;
      }
      if (landed) label = `${t("Landed")} · ${recordedTime(transition.Plane.At)}`;
      if (inactive) label = t("Paused");
      const aircraft = f.startsWith("@");
      const plane = found || last;
      const reg = aircraft && (plane?.Reg || localStorage.getItem(`registration:${f}`));
      const title = aircraft ? [reg || f.slice(1), plane?.Flight].filter(Boolean).join(" · ") : f;
      const focus = button(
        aircraft ? `✈ ${title}` : `◎ ${title} · ${label}`,
        () => focusFlight(f),
        `${t("Center map on tracked aircraft")} ${f}`,
      );
      if (aircraft) {
        const details = document.createElement("small");
        details.textContent = [reg && f.slice(1), plane?.Model, label].filter(Boolean).join(" · ");
        focus.append(document.createElement("br"), details);
        if (!inactive && data.sdkMissingRegistration?.[f]) {
          const warning = document.createElement("small");
          warning.className = "registration-warning";
          warning.textContent = "⚠ " + t("FR24 Unofficial: Registration unavailable. Other providers are unaffected.");
          focus.append(warning);
        }
      }
      focus.disabled = inactive;
      focus.classList.toggle("active", !cameraPaused && following === f);
      return row(
        focus,
        button(
          action,
          () => save({ Paused: inactive ? remaining : [...paused, f] }),
          `${action} ${f}`,
        ),
        button(
          t("Stop"),
          () => save({ Flights: config.Flights.filter((v) => v !== f), Paused: remaining }),
          `${t("Stop")} ${f}`,
        ),
      );
    }),
  );
  $("settings").disabled = config.Areas.length >= 4;
  $("settings").title = t("Up to 5 targets and 4 areas");
  $("areas").replaceChildren(
    ...config.Areas.map((a, i) => {
      const airport = data.airports[i];
      const name = airport
        ? [airport.IATA, airport.ICAO].filter(Boolean).join(" / ")
        : `#${i + 1} ${a.Lat.toFixed(2)}, ${a.Lon.toFixed(2)}`;
      const r = row(
        button(
          `${name} · ${a.Radius} NM`,
          () => focusArea(a),
          airport?.Name || name,
        ),
        button(t("Edit"), () => openArea(i)),
      );
      if (config.Areas.length > 1)
        r.append(
          button(
            "×",
            () => save({ Areas: config.Areas.filter((_, j) => j !== i) }),
            `${t("Remove area")} ${name}`,
          ),
        );
      return r;
    }),
  );
}
let saving = false;
async function save(change) {
  if (!config || saving) return;
  saving = true;
  try {
    const saved = await api("config", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ...config, ...change }),
    });
    $("dialog").close();
    await refresh();
    return saved;
  } catch (e) {
    alert(e instanceof TypeError ? t("Request failed. Try again.") : e.message);
  } finally {
    saving = false;
  }
}
function focusArea(area) {
  logs = false;
  choose(null);
  map.panTo(coords(area), { animate: false });
}
const airportPins = L.layerGroup().addTo(map);
map.createPane("airports").style.zIndex = 610;
let airportBounds, airportZoom, airportRequest;
async function updateAirportPins() {
  const zoom = map.getZoom(), view = map.getBounds();
  if (zoom === airportZoom && airportBounds?.contains(view)) return;
  airportRequest?.abort();
  if (zoom < 6) {
    airportBounds = null;
    airportPins.clearLayers();
    return;
  }
  const bounds = view.pad(0.3), request = airportRequest = new AbortController();
  const params = new URLSearchParams({south:bounds.getSouth(), north:bounds.getNorth(),
    west:bounds.getWest(), east:bounds.getEast()});
  let list;
  try {
    list = await api(`airports?${params}`, {signal:request.signal});
  } catch { return; }
  if (request.signal.aborted || map.getZoom() !== zoom) return;
  airportBounds = bounds;
  airportZoom = zoom;
  // Expanding the flight list can auto-pan the map and trigger this refresh.
  const placed = [];
  airportPins.eachLayer(pin => {
    if (pin.isPopupOpen() && bounds.contains(pin.getLatLng())) {
      placed.push(map.project(pin.getLatLng(), zoom));
    } else {
      airportPins.removeLayer(pin);
    }
  });
  const rank = a => (a.IATA ? 2 : 0) + (/international/i.test(a.Name) ? 1 : 0);
  list.sort((a,b) => rank(b)-rank(a) || a.Name.localeCompare(b.Name));
  for (const a of list) {
    if (!a.IATA && zoom < 9) continue;
    const code = a.IATA || a.ICAO;
    const pos = [a.Lat, a.Lon + 360*Math.round((map.getCenter().lng-a.Lon)/360)];
    const point = map.project(pos,zoom);
    if (placed.some(p => Math.abs(p.x-point.x)<56 && Math.abs(p.y-point.y)<44)) continue;
    placed.push(point);
    const badge = document.createElement("span");
    badge.textContent = code;
    const icon = L.divIcon({className:"airport-pin", html:badge, iconSize:[48,40], iconAnchor:[24,12],popupAnchor:[0,-12]});
    const marker = L.marker(pos,{pane:"airports",icon,alt:`${code} · ${a.Name}`});
    marker.bindTooltip(() => airportSummary(a), {className:"airport-summary", opacity:1});
    marker.on("popupopen", () => marker.closeTooltip());
    marker.bindPopup(" ", {className:"airport-popup"}).on("popupopen", () => {
      const box = document.createElement("div"), action = document.createElement("button");
      box.className = "airport-info";
      box.append(airportSummary(a, marker));
      action.textContent = t("Monitor nearby aircraft");
      action.onclick = () => {marker.closePopup(); visitAirport(code);};
      box.append(action);
      marker.getPopup().setContent(box);
    }).addTo(airportPins);
  }
}
function trafficChart({bins: hourly, end, hours}, interactive) {
  const section = document.createElement("section");
  section.className = "traffic-chart";
  const date = i => new Date(Date.parse(end) - (24-i)*hours*150000);
  const day = i => date(i).toLocaleDateString([], {month:"numeric",day:"numeric"});
  const time = i => date(i).toLocaleTimeString([], {hour:"2-digit", minute:"2-digit", hourCycle:"h23", ...(hours%2 ? {second:"2-digit"} : {})});
  const stamp = i => (hours>24 ? day(i)+" " : "")+time(i);
  const caption = `${hours*2.5} ${t("min per point · Device time")}`;
  const peak = hourly.reduce((best, [a,b], i) => a+b > hourly[best][0]+hourly[best][1] ? i : best, 0);
  const max = Math.ceil(Math.max(...hourly.flat())/2)*2;
  const x = i => 24 + i*10, y = n => 80 - 70*n/max;
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 275 103");
  function draw(tag, attrs, text) {
    const el = document.createElementNS(svg.namespaceURI, tag);
    for (const [key,value] of Object.entries(attrs)) el.setAttribute(key,value);
    if (text !== undefined) el.textContent = text;
    return svg.appendChild(el);
  }
  for (const n of [0,max/2,max]) {
    draw("path", {d:`M24 ${y(n)}h230`,stroke:"currentColor",opacity:.2});
    draw("text", {x:18,y:y(n)+4,"text-anchor":"end"},n);
  }
  for (const i of [0,8,16,23]) draw("text", {x:x(i),y:98,"text-anchor":"middle"},hours>48 ? day(i) : time(i));
  for (const j of [0,1]) draw("polyline", {
    points:hourly.map((pair,i)=>`${x(i)},${y(pair[j])}`).join(" "),
    fill:"none",stroke:`var(--series${j})`,"stroke-width":2,"stroke-dasharray":j?"4 2":"none"
  });
  const cursor = draw("path", {stroke:"currentColor",opacity:.6});
  const detail = document.createElement("div");
  const slider = document.createElement("input");
  slider.type = "range";
  slider.min = 0;
  slider.max = 23;
  slider.setAttribute("aria-label",caption);
  function select(i) {
    const [a,b] = hourly[i];
    cursor.setAttribute("d",`M${x(i)} 6V82`);
    const landing = document.createElement("span"), takeoff = document.createElement("span");
    landing.style.color = "var(--series0)";
    takeoff.style.color = "var(--series1)";
    landing.textContent = `↘ ${a}`;
    takeoff.textContent = `↗ ${b}`;
    detail.replaceChildren(`${i===peak?t("Peak")+" · ":""}${stamp(i)}–${stamp(i+1)} · ${a+b} (`, landing, " / ", takeoff, ")");
    slider.value = i;
    slider.setAttribute("aria-valuetext",`${time(i)} ${t("Landings")} ${a}, ${t("Takeoffs")} ${b}`);
  }
  select(peak);
  section.append(caption,svg,detail);
  if (interactive) {
    slider.oninput = () => select(Number(slider.value));
    svg.onpointermove = svg.onpointerdown = e => {
      const rect = svg.getBoundingClientRect();
      select(Math.max(0,Math.min(23,Math.round(((e.clientX-rect.left)*275/rect.width-24)/10))));
    };
    section.append(slider);
  }
  return section;
}
function airportFlights(summary, marker, code) {
  const flights = summary.flights;
  const panel = document.createElement("details"), heading = document.createElement("summary");
  panel.className = "airport-flights";
  heading.textContent = `${t("Flights")} (${flights.length.toLocaleString()})`;
  const search = document.createElement("input"), list = document.createElement("div");
  search.type = "search";
  search.placeholder = t("Flight, registration or hex");
  search.setAttribute("aria-label", search.placeholder);
  panel.append(heading, search, list);
  const date = new Intl.DateTimeFormat(undefined, {dateStyle:"short", timeStyle:"short"});
  function filter() {
    const query = search.value.trim().toUpperCase();
    list.replaceChildren();
    list.scrollTop = 0;
    let index = 0;
    function more() {
      let shown = 0;
      while (index < flights.length && shown < 50) {
        const f = flights[index++];
        const labels = [f.plane.Flight,f.plane.Reg,f.plane.Hex].filter(Boolean);
        if (query && !labels.some(v => v.toUpperCase().includes(query))) continue;
        const row = document.createElement("button"), id = document.createElement("strong");
        row.className = "airport-flight";
        row.onclick = () => {
          replayAirport(code, marker, summary, f.at);
        };
        id.textContent = labels.join(" · ");
        row.append(id, document.createElement("br"), f.landing ? "↘ " + t("Landing") : "↗ " + t("Takeoff"), " · ", date.format(new Date(f.at)));
        list.append(row);
        shown++;
      }
      if (index < flights.length) {
        const button = document.createElement("button");
        button.textContent = t("Show more");
        button.onclick = event => {
          // Once detached, Leaflet can mistake the button click for a map click.
          event.stopPropagation();
          button.remove();
          more();
        };
        list.append(button);
      }
      if (!list.childElementCount) list.textContent = t("No matching flights");
    }
    more();
  }
  search.oninput = filter;
  panel.ontoggle = () => {
    if (panel.open) filter();
    if (panel.isConnected) marker.getPopup().update();
  };
  return panel;
}
function airportSummary(a, marker) {
  const box = document.createElement("div");
  box.className = "airport-stats";
  const title = document.createElement("strong"), period = document.createElement("div"), stats = document.createElement("div");
  title.textContent = `${[a.IATA,a.ICAO].filter(Boolean).join(" / ")} · ${a.Name}`;
  period.textContent = t("Recorded within 3 km · Last 24 hours");
  stats.textContent = t("Loading activity…");
  box.append(title, period, stats);
  let request;
  async function load(hours) {
    if (!box.isConnected) return;
    request?.abort();
    request = new AbortController();
    const {signal} = request;
    stats.textContent = t("Loading activity…");
    try {
      const data = await api(`airports/${encodeURIComponent(a.IATA || a.ICAO)}/summary?hours=${hours}${marker ? "&flights=1" : ""}`, {signal});
      if (signal.aborted || !box.isConnected) return;
      if (marker) {
        const form = document.createElement("form");
        const amount = document.createElement("input"), unit = document.createElement("select");
        amount.type = "number";
        amount.min = 1;
        amount.required = true;
        amount.setAttribute("aria-label", t("Last"));
        unit.add(new Option(t("Hours"),"1"));
        unit.add(new Option(t("Days"),"24"));
        unit.value = data.hours%24 ? "1" : "24";
        amount.value = data.hours/Number(unit.value);
        unit.onchange = () => amount.max = data.days*24/Number(unit.value);
        unit.onchange();
        const apply = document.createElement("button");
        apply.textContent = t("Apply");
        form.append(t("Last"),amount,unit,apply);
        form.onsubmit = e => {
          e.preventDefault();
          load(Number(amount.value)*Number(unit.value));
        };
        period.replaceChildren(`3 km · ${data.hours} h · ${t("Retention (days)")}: ${data.days}`,form);
      }
      if (!data.landings && !data.takeoffs) {
        stats.textContent = t("No recorded activity");
        return;
      }
      stats.replaceChildren();
      for (const [label, value, icon] of [["Landings", data.landings,"↘ "], ["Takeoffs", data.takeoffs,"↗ "], ["Distinct aircraft", data.aircraft,""]]) {
        const row = document.createElement("div"), count = document.createElement("b");
        count.textContent = value.toLocaleString();
        row.append(icon+t(label), count);
        stats.append(row);
      }
      if (data.bins && box.isConnected) {
        stats.append(trafficChart(data, !!marker));
      }
      if (marker && data.flights?.length) {
        const code = a.IATA || a.ICAO;
        const replay = document.createElement("button");
        replay.textContent = t("Airport replay");
        replay.onclick = () => replayAirport(code, marker, data);
        stats.append(replay, airportFlights(data, marker, code));
      }
    } catch {
      if (!signal.aborted) stats.textContent = t("Activity unavailable");
    } finally {
      if (marker && !signal.aborted && box.isConnected) marker.getPopup().update();
    }
  }
  setTimeout(() => load(24), 150);
  return box;
}
map.on("moveend", updateAirportPins);
updateAirportPins();
async function visitAirport(code) {
  if (!config) return;
  const existing = config.Areas.find(
    (a, i) =>
      a.Airport === code ||
      [lastState.airports[i]?.IATA, lastState.airports[i]?.ICAO].includes(code),
  );
  if (existing) {
    $("flight").value = "";
    return focusArea(existing);
  }
  if (config.Areas.length >= 4)
    return toast(t("Up to 5 targets and 4 areas"));
  const saved = await save({
    Areas: [...config.Areas, { Airport: code, Radius: config.Areas[0].Radius }],
  });
  if (!saved) return;
  $("flight").value = "";
  focusArea(saved.Areas.at(-1));
  $("monitors").scrollTop = $("monitors").scrollHeight;
  toast(
    t("Switched to {0}. Nearby aircraft will appear on the next update.", code),
  );
}
const airportOptions = $("airportOptions"), trackInput = $("flight");
let airportTimer, airportSearch, airportIndex = -1;
function closeAirportOptions() {
  clearTimeout(airportTimer);
  airportSearch?.abort();
  airportOptions.hidden = true;
  airportOptions.replaceChildren();
  airportIndex = -1;
  trackInput.removeAttribute("aria-activedescendant");
  if (trackInput.hasAttribute("role")) trackInput.setAttribute("aria-expanded", "false");
}
function suggestAirports() {
  closeAirportOptions();
  const q = trackInput.value.trim();
  if ($("trackMode").value !== "airport" || q.length < 2) return;
  airportTimer = setTimeout(async () => {
    airportSearch = new AbortController();
    const {signal} = airportSearch;
    let rows;
    try {
      rows = await api(`airports/search?q=${encodeURIComponent(q)}`, {signal});
    } catch { return; }
    if (signal.aborted || !rows.length) return;
    rows.forEach((a,i) => {
      const option = document.createElement("div");
      option.id = `airport-option-${i}`;
      option.setAttribute("role", "option");
      option.textContent = `${[a.IATA,a.ICAO].filter(Boolean).join(" / ")} · ${a.Name}`;
      option.onmousedown = e => e.preventDefault();
      option.onclick = () => {
        trackInput.value = a.IATA || a.ICAO;
        closeAirportOptions();
      };
      airportOptions.append(option);
    });
    airportOptions.style.width = `${$("track").clientWidth}px`;
    airportOptions.hidden = false;
    trackInput.setAttribute("aria-expanded", "true");
  }, 160);
}
trackInput.addEventListener("input", suggestAirports);
trackInput.addEventListener("focus", suggestAirports);
trackInput.addEventListener("blur", closeAirportOptions);
trackInput.addEventListener("keydown", e => {
  if (e.key === "Escape") return closeAirportOptions();
  if (airportOptions.hidden || e.isComposing) return;
  const options = airportOptions.children;
  if (e.key === "Enter" && airportIndex >= 0) {
    e.preventDefault();
    return options[airportIndex].click();
  }
  if (!["ArrowDown", "ArrowUp"].includes(e.key)) return;
  e.preventDefault();
  options[airportIndex]?.setAttribute("aria-selected", "false");
  airportIndex = e.key === "ArrowDown" ? (airportIndex+1)%options.length : airportIndex <= 0 ? options.length-1 : airportIndex-1;
  const current = options[airportIndex];
  current.setAttribute("aria-selected", "true");
  trackInput.setAttribute("aria-activedescendant", current.id);
  current.scrollIntoView({block:"nearest"});
});
$("trackMode").onchange = () => {
  closeAirportOptions();
  const airport = $("trackMode").value === "airport";
  for (const [attr,value] of Object.entries({role:"combobox", "aria-controls":"airportOptions", "aria-expanded":"false", "aria-autocomplete":"list", autocomplete:"off"})) {
    if (airport) trackInput.setAttribute(attr,value);
    else trackInput.removeAttribute(attr);
  }
  const [hint,pattern,max] = {
    flight: ["Callsign, e.g. QQE525", "[a-zA-Z0-9]{1,8}", 8],
    aircraft: ["Registration or Hex", "[A-Za-z0-9\\-]{2,12}", 12],
    airport: ["Airport name or code", "[a-zA-Z]{3,4}", 80],
  }[$("trackMode").value];
  const input = $("flight");
  input.placeholder = t(hint);
  input.setAttribute("aria-label", t(hint));
  input.pattern = pattern;
  input.maxLength = max;
  input.value = "";
};
$("track").onsubmit = async (e) => {
  e.preventDefault();
  const value = $("flight").value.toUpperCase();
  const mode = $("trackMode").value;
  if (mode === "airport") {
    closeAirportOptions();
    return visitAirport(value);
  }
  if (mode === "aircraft" && !/^[A-F0-9]{6}$/.test(value)) {
    const submit = $("track").querySelector("button");
    submit.disabled = true;
    submit.textContent = t("Looking up…");
    let hex;
    try {
      const record = await api(`registration/${encodeURIComponent(value)}`);
      hex = record?.mode_s?.toUpperCase();
      if (record?.registration?.toUpperCase() !== value || !/^[A-F0-9]{6}$/.test(hex)) throw Error();
    } catch {
      return toast(t("Could not verify registration. Check it or enter the ICAO Hex."));
    } finally {
      submit.disabled = false;
      submit.textContent = t("Track");
    }
    if ($("trackMode").value !== mode || $("flight").value.toUpperCase() !== value) return;
    localStorage.setItem(`registration:@${hex}`, value);
    return trackFlight("@" + hex);
  }
  trackFlight(mode === "aircraft" ? "@" + value : value);
};
async function trackFlight(flight) {
  if (!config) return;
  if (!config.Flights.includes(flight)) {
    if (config.Flights.length >= 5)
      return toast(t("Up to 5 targets and 4 areas"));
    if (saving) return;
    const submit = $("track").querySelector("button");
    submit.disabled = true;
    submit.textContent = t("Looking up…");
    try {
      if (!(await save({ Flights: [flight, ...config.Flights] }))) return;
    } finally {
      submit.disabled = false;
      submit.textContent = t("Track");
    }
  }
  $("flight").value = "";
  $("monitors").scrollTop = 0;
  focusFlight(flight);
}
function focusFlight(flight) {
  const target = planes.find(p => matchesTarget(flight,p));
  logs = false;
  if (!target) {
    const last = lastState?.lastKnown?.[flight];
    if (last) {
      choose(last, flight);
      return toast(
        arrivalLabel(last) || t("Last known position. Following resumes when the signal returns."),
      );
    }
    choose(null);
    following = flight;
    renderMonitors(lastState);
    return toast(
      t(
        "Waiting for signal. The map will follow the aircraft when it returns.",
      ),
    );
  }
  choose(target, flight);
}
$("follow").onclick = () => trackFlight(selected.Flight);
$("followAircraft").onclick = () => trackFlight(aircraftKey(selected));
function setCoords(lat, lon) {
  $("lat").value = lat.toFixed(5);
  $("lon").value = lon.toFixed(5);
}
let editingArea, editingRevision;
$("settings").onclick = () => openArea(-1);
function openArea(index) {
  if (!config) return toast(t("Loading monitoring area. Try again shortly."));
  resetLocation();
  editingArea = index;
  editingRevision = config.Revision;
  const area = config.Areas[index],
    center = map.getCenter().wrap();
  setCoords(area?.Lat ?? center.lat, area?.Lon ?? center.lng);
  $("radius").value = area?.Radius ?? config.Areas[0].Radius;
  $("dialog").showModal();
}
$("cancel").onclick = () => $("dialog").close();
let locationRequest = 0;
function locationStatus(message, busy = false, offerIP = false) {
  $("locationStatus").textContent = message;
  $("approximate").hidden = !offerIP;
  $("locate").disabled = $("applyArea").disabled = busy;
}
function resetLocation() {
  locationRequest++;
  locationStatus("");
}
$("dialog").onclose = resetLocation;
$("lat").oninput = $("lon").oninput = resetLocation;
$("center").onclick = () => {
  resetLocation();
  const c = map.getCenter().wrap();
  setCoords(c.lat, c.lng);
};
function devicePosition(retry) {
  return new Promise((resolve, reject) =>
    navigator.geolocation.getCurrentPosition(resolve, reject, {
      enableHighAccuracy: retry,
      timeout: retry ? 12000 : 7000,
      maximumAge: retry ? 0 : 60000,
    }),
  );
}
$("locate").onclick = async () => {
  const id = ++locationRequest;
  if (!window.isSecureContext)
    return locationStatus(
      t("Location requires HTTPS or localhost."),
      false,
      true,
    );
  if (!navigator.geolocation)
    return locationStatus(
      t("Geolocation unavailable. Use the map center or IP location."),
      false,
      true,
    );
  locationStatus(t("Locating… Allow location access in your browser."), true);
  for (const retry of [false, true]) {
    try {
      const { coords } = await devicePosition(retry);
      if (id !== locationRequest) return;
      setCoords(coords.latitude, coords.longitude);
      locationStatus(
        t(
          "Location found within {0} m. Select Apply area to update.",
          Math.ceil(coords.accuracy),
        ),
      );
      return;
    } catch (err) {
      if (id !== locationRequest) return;
      if (err.code === 1 || err.name === "SecurityError")
        return locationStatus(
          t(
            "Location denied. Enable location access in browser and system settings, then retry.",
          ),
          false,
          true,
        );
      if (!retry) {
        locationStatus(t("Location unavailable. Retrying…"), true);
        continue;
      }
      const reason =
        err.code === 3 ? t("Location timed out") : t("Location unavailable");
      locationStatus(
        t("{0}. Check location services and Wi-Fi or try IP location.", reason),
        false,
        true,
      );
    }
  }
};
$("ipLocate").onclick = async () => {
  const id = ++locationRequest;
  locationStatus(t("Estimating city…"), true);
  try {
    const res = await fetch("https://get.geojs.io/v1/ip/geo.json", {
      credentials: "omit",
      referrerPolicy: "no-referrer",
      signal: AbortSignal.timeout(8000),
    });
    if (!res.ok) throw Error();
    const data = await res.json();
    if (id !== locationRequest) return;
    const lat = parseFloat(data.latitude),
      lon = parseFloat(data.longitude);
    if (!(Math.abs(lat) <= 85 && Math.abs(lon) <= 180)) throw Error();
    setCoords(lat, lon);
    locationStatus(
      t(
        "IP estimate: {0}. Check the location before applying.",
        data.city || t("Unknown city"),
      ),
    );
  } catch {
    if (id === locationRequest)
      locationStatus(
        t("IP lookup failed. Move the map to your area and choose Map center."),
        false,
        true,
      );
  }
};
$("area").onsubmit = async (e) => {
  e.preventDefault();
  const areas = [...config.Areas],
    i = editingArea < 0 ? areas.length : editingArea,
    old = areas[i];
  areas[i] = {
    Airport:
      old &&
      +$("lat").value === +old.Lat.toFixed(5) &&
      +$("lon").value === +old.Lon.toFixed(5)
        ? old.Airport
        : "",
    Lat: +$("lat").value,
    Lon: +$("lon").value,
    Radius: +$("radius").value,
  };
  const saved = await save({ Areas: areas, Revision: editingRevision });
  if (saved) focusArea(saved.Areas[i]);
};
const pollProviders = {
  adsb: "adsb.lol",
  fi: "adsb.fi",
  airplanes: "Airplanes.live",
  opensky: "OpenSky",
  exchange: "ADS-B Exchange",
  fr24: "Flightradar24",
};
const providerSites = {
  adsb: "https://adsb.lol/",
  fi: "https://adsb.fi/",
  airplanes: "https://airplanes.live/",
  opensky: "https://opensky-network.org/",
  exchange: "https://www.adsbexchange.com/",
  fr24: "https://www.flightradar24.com/",
};
const sdkFields = {
  window: ["Flight dedup (s)", 15, 1, 60],
  daily: ["Daily limit", 0, 0, 100000000],
  monthly: ["Monthly limit", 0, 0, 100000000],
  interval: ["Base interval (s, 0 = off)", 60, 0, 3600],
  area: ["Area interval (s)", 0, 0, 3600],
  areaWindow: ["Area dedup (s)", 15, 1, 60],
  coverage: ["Min. coverage (%)", 60, 1, 100],
  resample: ["Resample (min)", 10, 1, 60],
  delay: ["Signal gap (s)", 120, 60, 86400],
  spacing: ["Between batches (s)", 15, 10, 3600],
  cooldown: ["Error cooldown (s)", 600, 60, 86400],
  timeout: ["Lookup timeout (s)", 10, 1, 60],
};
function fillPolling(values, rules = {}) {
  $("adaptive").checked = !values.sdk?.fixed;
  const root = $("providerRules");
  root.replaceChildren();
  for (const [id, name] of Object.entries({...pollProviders, sdk: "FR24 unofficial (SDK)"})) {
    const p = rules[name] || {
      mode: id === "fr24" ? "tracking" : "all",
      delay: 120,
      area: 0,
      daily: 0,
      monthly: 0,
    };
    const group = document.createElement("fieldset");
    group.dataset.id = id;
    const legend = document.createElement("legend");
    const link = document.createElement("a");
    link.href = id === "sdk" ? "https://github.com/JeanExtreme002/FlightRadarAPI/tree/main/go" : providerSites[id];
    link.target = "_blank";
    link.rel = "noopener noreferrer";
    link.textContent = name;
    const badge = document.createElement("span");
    badge.className = "providerStatus";
    legend.append(link, badge);
    group.append(legend);
    function field(label, key, value, min, max) {
      const row = document.createElement("label"),
        el = document.createElement(["mode","strategy"].includes(key) ? "select" : "input");
      row.append(t(label), el);
      group.append(row);
      el.name = key === id ? id : `${id}-${key}`;
      if (key === "strategy") {
        el.add(new Option(t("Smart"), "smart"));
        el.add(new Option(t("Standard"), "standard"));
        if (id !== "opensky") el.add(new Option(t("Alternating"), "alternating"));
      } else if (key === "mode") {
        for (const [mode, title] of Object.entries({
          all: "Callsigns and areas",
          tracking: "Tracked callsigns only",
          area: "Areas only",
          fallback: "Fallback only",
          disabled: "Disabled",
        }))
          el.add(new Option(t(title), mode));
      } else
        Object.assign(el, {
          type: "number",
          required: true,
          min,
          max,
          step: 1,
        });
      el.value = value;
    }
    if (id === "sdk") {
      const intro = document.createElement("small");
      intro.textContent = t("Each batch checks all eligible callsigns, up to four at a time. Each callsign uses one or two requests.");
      group.append(intro);
      field("Mode", "mode", values.sdk?.mode || "fallback");
      field("Strategy", "strategy", values.sdk?.strategy || "smart");
      for (const [key, [label, initial, min, max]] of Object.entries(sdkFields))
        field(label, key, values.sdk?.[key] ?? initial, min, max);
      group.append(document.createElement("output"));
      root.append(group);
      continue;
    }
    field("Mode", "mode", p.mode);
    field("Strategy", "strategy", p.strategy || "smart");
    field("Flight dedup (s)", "window", p.window || 15, 1, 60);
    field("Area dedup (s)", "areaWindow", p.areaWindow || p.window || 15, 1, 60);
    field("Min. coverage (%)", "coverage", p.coverage || 60, 1, 100);
    field("Resample (min)", "resample", p.resample || 10, 1, 60);
    if (["exchange", "fr24"].includes(id)) {
      const row = document.createElement("label"), box = document.createElement("input");
      Object.assign(box, {type:"checkbox", name:`${id}-paidBackup`, checked:!!p.paidBackup});
      row.append(t("Allow paid coverage checks"), box);
      group.append(row);
    }
    field(
      "Base interval (s)",
      id,
      values[id],
      id === "opensky" ? 24 : ["fi", "fr24"].includes(id) ? 0 : 10,
      3600,
    );
    field("Area interval (s)", "area", p.area, 0, 3600);
    field("Signal gap (s)", "delay", p.delay, 60, 86400);
    field("Daily limit", "daily", p.daily, 0, 100000000);
    field("Monthly limit", "monthly", p.monthly, 0, 100000000);
    group.append(document.createElement("output"));
    root.append(group);
  }
  updateUsage();
}
function updateUsage() {
  for (const group of $("providerRules").children) {
    const id = group.dataset.id,
      name = id === "sdk" ? "FR24 unofficial" : pollProviders[id],
      field = (k) => group.elements.namedItem(`${id}-${k}`);
    const badge = group.querySelector(".providerStatus");
    const status = (id === "opensky" ? lastState.openSky.status : lastState.sources?.[name]) || "Standby";
    badge.textContent = t(status);
    badge.dataset.state = status === "Online" ? "online" :
      ["Disabled", "No API key", "Standby"].includes(status) ? "idle" : "warning";
    if (id === "sdk") {
      const mode = field("mode").value;
      const areas = ["area", "all"].includes(mode);
      field("delay").parentElement.hidden = mode !== "fallback";
      field("spacing").parentElement.hidden = mode === "area";
      field("area").parentElement.hidden = !areas;
      field("window").parentElement.hidden = mode === "area" || field("strategy").value !== "smart";
      for (const key of ["areaWindow", "coverage", "resample"])
        field(key).parentElement.hidden = !areas || field("strategy").value !== "smart";
      group.querySelector("small").textContent = t(areas
        ? "Area polling includes followed aircraft. Area interval 0 uses the base interval."
        : "Each batch checks all eligible callsigns, up to four at a time. Each callsign uses one or two requests.");
      for (const interval of [field("interval"), field("area")])
        interval.setCustomValidity(+interval.value > 0 && +interval.value < 10 ? t("Minimum nonzero interval: {0}s", 10) : "");
      const usage = lastState.usage?.[name];
      group.querySelector("output").textContent = t("Requests: {0} today · {1} this month", usage?.today ?? 0, usage?.month ?? 0);
      continue;
    }
    const mode = field("mode").value,
      base = group.elements.namedItem(id),
      area = field("area");
    const tracking = ["tracking", "all", "fallback"].includes(mode),
      areas = ["area", "all"].includes(mode);
    area.parentElement.hidden = !areas;
    const smart = field("strategy").value === "smart";
    field("window").parentElement.hidden = !smart || !tracking;
    for (const k of ["areaWindow", "coverage", "resample", "paidBackup"]) {
      if (field(k)) field(k).parentElement.hidden = !smart || !areas ||
        (["coverage", "resample"].includes(k) && field("paidBackup")?.checked === false);
    }
    field("delay").parentElement.hidden = mode !== "fallback";
    const min = id === "opensky" ? 24 : 10;
    for (const el of [base, area])
      el.setCustomValidity(
        +el.value > 0 && +el.value < min
          ? t("Minimum nonzero interval: {0}s", min)
          : "",
      );
    const u = lastState.usage?.[name] || { today: 0, month: 0 };
    const n = lastState.config.Flights.length,
      a = lastState.areaCount;
    const batch = ["exchange", "fr24", "opensky"].includes(id);
    const sec = +base.value,
      areaSec = +area.value || sec;
    const flights =
      tracking && n && sec ? Math.ceil(86400 / sec) * (batch ? 1 : n) : 0;
    const boxes =
      areas && sec
        ? Math.ceil(86400 / areaSec) * a
        : 0;
    const enabled = {
      adsb: true,
      fi: true,
      opensky: lastState.skySaved || lastState.skyEnv,
      exchange: lastState.exchangeSaved || lastState.exchangeEnv,
      fr24: lastState.fr24Saved || lastState.fr24Env,
      airplanes: lastState.keySaved || lastState.keyEnv,
    }[id];
    const estimate = !enabled
      ? 0
      : field("strategy").value === "alternating" && sec === areaSec
        ? Math.max(flights, boxes)
        : flights + boxes;
    const fmt = (x) => x.toLocaleString(locale);
    const lines = [
      t("Today: {0} · Month: {1}", fmt(u.today), fmt(u.month)),
      t("Scheduled estimate: {0}/day", fmt(estimate)),
    ];
    if (!enabled) lines.push(t("No API key configured"));
    const remaining = [
      +field("daily").value ? +field("daily").value - u.today : Infinity,
      +field("monthly").value ? +field("monthly").value - u.month : Infinity,
    ];
    if (Math.min(...remaining) < Infinity)
      lines.push(
        t("Remaining now: {0}", fmt(Math.max(0, Math.min(...remaining)))),
      );
    if (id === "opensky" && lastState.openSky.remaining != null)
      lines.push(t("{0} credits left", fmt(lastState.openSky.remaining)));
    group.querySelector("output").textContent = lines.join("\n");
  }
}
$("providerRules").oninput = updateUsage;
$("fiSettings").onclick = () => {
  $("pollSettings").click();
  $("pollForm").elements.namedItem("fi").select();
};
$("pollSettings").onclick = () => {
  if (!lastState) return toast(t("Connection error"));
  fillPolling(lastState.polling, lastState.rules);
  $("pollDialog").showModal();
  $("pollDialog").scrollTop = 0;
};
function openSDKSettings() {
  if (!lastState) return;
  if (!$("pollDialog").open) $("pollSettings").click();
  const input = $("pollForm").elements.namedItem("sdk-interval");
  input.focus({ preventScroll: true });
  input.closest("fieldset").scrollIntoView({ block: "center" });
  if (location.hash === "#polling-sdk") history.replaceState(null, "", location.pathname + location.search);
}
window.addEventListener("hashchange", () => {
  if (location.hash === "#polling-sdk") openSDKSettings();
});
$("pollDefaults").onclick = () =>
  fillPolling({
    adsb: lastState.adsbDefault,
    airplanes: 12,
    opensky: 24,
    exchange: 30,
    fr24: 0,
    fr24Areas: 0,
    fi: 20,
  });
$("pollCancel").onclick = () => $("pollDialog").close();
$("pollForm").onsubmit = async (e) => {
  e.preventDefault();
  const form = new FormData(e.currentTarget),
    values = { rules: {} };
  for (const [id, name] of Object.entries(pollProviders)) {
    values[id] = Number(form.get(id));
    const rule = { mode: form.get(`${id}-mode`) };
    rule.strategy = form.get(`${id}-strategy`);
    rule.paidBackup = form.has(`${id}-paidBackup`);
    for (const k of ["area", "delay", "daily", "monthly", "window", "areaWindow", "coverage", "resample"])
      rule[k] = Number(form.get(`${id}-${k}`));
    values.rules[name] = rule;
  }
  values.sdk = Object.fromEntries(Object.keys(sdkFields).map(key => [key, Number(form.get(`sdk-${key}`))]));
  values.sdk.mode = form.get("sdk-mode");
  values.sdk.fixed = !form.has("adaptive");
  values.sdk.strategy = form.get("sdk-strategy");
  values.fr24Areas = Number(
    ["area", "all"].includes(values.rules.Flightradar24.mode),
  );
  const submit = $("pollForm").querySelector(".accent");
  submit.disabled = true;
  try {
    await api("polling", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(values),
    });
    $("pollDialog").close();
    toast(t("Polling intervals saved"));
    await refresh();
  } catch (err) {
    alert(
      err instanceof TypeError ? t("Request failed. Try again.") : err.message,
    );
  } finally {
    submit.disabled = false;
  }
};
$("keySettings").onclick = () => $("keyDialog").showModal();
$("cancelKey").onclick = () => $("keyDialog").close();
$("cancelSky").onclick = () => $("keyDialog").close();
$("cancelAdsb").onclick = () => $("keyDialog").close();
$("cancelExchange").onclick = () => $("keyDialog").close();
$("cancelFR24").onclick = () => $("keyDialog").close();
$("fr24Form").onsubmit = (e) => {
  e.preventDefault();
  changeKey(false, "fr24-key");
};
$("removeFR24").onclick = () => {
  if (confirm(t("Clear the saved Flightradar24 token?")))
    changeKey(true, "fr24-key");
};
$("exchangeForm").onsubmit = (e) => {
  e.preventDefault();
  changeKey(false, "exchange-key");
};
$("removeExchange").onclick = () => {
  if (confirm(t("Clear the saved ADS-B Exchange key?")))
    changeKey(true, "exchange-key");
};
$("keyDialog").onclose = () => {
  $("exchangeForm").reset();
  $("fr24Form").reset();
  $("adsbForm").reset();
  $("keyForm").reset();
  $("skyForm").reset();
};
const keyForms = {
  adsb: "adsbForm",
  airplanes: "keyForm",
  sky: "skyForm",
  exchange: "exchangeForm",
  fr24: "fr24Form",
};
for (const provider of Object.keys(keyForms)) {
  $(provider + "Tab").onclick = () => {
    for (const [name, form] of Object.entries(keyForms)) {
      $(form).hidden = name !== provider;
      $(name + "Tab").classList.toggle("active", name === provider);
    }
  };
}
$("adsbForm").onsubmit = (e) => {
  e.preventDefault();
  changeKey(false, "adsb-key");
};
$("removeAdsb").onclick = () => {
  if (confirm(t("Clear the saved adsb.lol key?"))) changeKey(true, "adsb-key");
};
$("skyForm").onsubmit = (e) => {
  e.preventDefault();
  changeKey(false, "opensky");
};
$("removeSky").onclick = () => {
  if (confirm(t("Clear saved OpenSky credentials?")))
    changeKey(true, "opensky");
};
async function changeKey(clear, endpoint = "airplanes-key") {
  const buttons = document.querySelectorAll("#keyDialog button");
  buttons.forEach((b) => (b.disabled = true));
  try {
    await api(
      endpoint,
      clear
        ? { method: "DELETE" }
        : {
            method: "PUT",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(
              endpoint === "opensky"
                ? {
                    id: $("skyID").value.trim(),
                    secret: $("skySecret").value.trim(),
                  }
                : {
                    key: $(
                      endpoint === "adsb-key"
                        ? "adsbKey"
                        : endpoint === "exchange-key"
                          ? "exchangeKey"
                          : endpoint === "fr24-key"
                            ? "fr24Key"
                            : "apiKey",
                    ).value.trim(),
                  },
            ),
          },
    );
    $("keyDialog").close();
    toast(
      clear
        ? t("Saved key cleared")
        : t("Key saved. It will be checked on the next update."),
    );
    await refresh();
  } catch (e) {
    alert(e instanceof TypeError ? t("Request failed. Try again.") : e.message);
  } finally {
    buttons.forEach((b) => (b.disabled = false));
  }
}
$("keyForm").onsubmit = (e) => {
  e.preventDefault();
  changeKey(false);
};
$("removeKey").onclick = () => {
  if (confirm(t("Clear the saved Airplanes.live key?"))) changeKey(true);
};
function translateMap() {
  for (const [selector, text] of [
    [".leaflet-control-zoom-in", "Zoom in"],
    [".leaflet-control-zoom-out", "Zoom out"],
  ]) {
    const button = document.querySelector(selector);
    button.title = t(text);
    button.setAttribute("aria-label", t(text));
  }
}
function localizeDashboard() {
  localizePage();
  translateMap();
  notifyLabel();
  $("message").hidden = true;
  if (lastState) renderStatus(lastState);
  else $("clock").textContent = t("Connecting…");
  if (!referenceRoute) routeExpiry = 0;
  draw();
  renderRoute();
}
$("language").onchange = (event) => {
  locale = event.target.value;
  localStorage.setItem("language", locale);
  localizeDashboard();
};
localizeDashboard();
setBasemap(localStorage.basemap === "dark" ? "dark" : "osm");
tiles.addTo(map);
refresh();
setInterval(refresh, 12000);
