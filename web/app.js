const $ = (id) => document.getElementById(id);
const map = L.map("map").setView([22.308, 113.918], 9);
const osmCredit =
  '© <a href="https://www.openstreetmap.org/copyright">OpenStreetMap contributors</a>';
const tiles = L.tileLayer("https://tile.openstreetmap.org/{z}/{x}/{y}.png", {
  maxZoom: 19,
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
const destinationLine = L.polyline([], {
  color: "#a855f7",
  weight: 3,
  dashArray: "8 7",
  interactive: false,
}).addTo(map);

function drawDestinationLine() {
  if (!selected || !destinationPoint) {
    destinationLine.setLatLngs([]);
    return;
  }
  const [lat, lon] = destinationPoint;
  // Use the nearest world copy for flights crossing the date line.
  const end = lon + 360 * Math.round((selected.Lon - lon) / 360);
  destinationLine.setLatLngs([coords(selected), [lat, end]]);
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
      if (config?.Flights.includes(p.Flight)) view.extend(coords(p));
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
  radius: 20 * 1852,
  color: "#ffc45e",
  weight: 1,
  dashArray: "4 6",
  fillOpacity: 0.035,
  interactive: false,
});
let focusKey = "",
  focusQueue = Promise.resolve();
function focusedPlane() {
  if (!selected || !config?.Flights.includes(selected.Flight)) return null;
  return planes.find(
    (p) =>
      p.Hex === selected.Hex &&
      p.Flight === selected.Flight &&
      Date.now() - Date.parse(p.At) < 60000,
  );
}
function syncFocus(renew = false) {
  const p = document.hidden ? null : focusedPlane();
  const key = p ? `${p.Flight}:${p.Hex}` : "";
  const changed = key !== focusKey;
  if (!changed && (!renew || !key)) return;
  focusKey = key;
  const body = JSON.stringify({
    Tab: focusTab,
    Flight: p?.Flight,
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
  return selected && planes.some(p => p.Hex === selected.Hex && p.At === selected.At);
}
function draw() {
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
      "Nearby aircraft within 20 NM: {0}",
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
  const visible = missing ? [...planes, selected] : planes;
  for (const p of visible) {
    const active = p.Hex === selected?.Hex && p.At === selected.At,
      stale = active && missing,
      color = active
        ? "#ffc45e"
        : config.Flights.includes(p.Flight)
          ? "#62eb96"
          : p.Ground
            ? "#abb5c4"
            : "#5ce9ff";
    const icon = L.divIcon({
      className: "jet",
      iconSize: [26, 26],
      html: `<svg viewBox="0 0 32 32" style="transform:rotate(${p.Track ?? 0}deg)" fill="${color}" stroke="#091521" stroke-width="1"><path d="M16 1Q19 2 19 11L30 18V21L18 18L18 25L23 28V31L16 29L9 31V28L14 25L14 18L2 21V18L13 11Q13 2 16 1Z"/></svg>`,
    });
    const label = stale ? `${t('Last seen')} ${time(p.At)}` : altitude(p);
    L.marker(coords(p), { icon, zIndexOffset: active ? 1000 : 0, opacity: stale ? 0.7 : 1 })
      .bindTooltip(nameOf(p) + " · " + label, {
        permanent: active,
        direction: "top",
        offset: [0, -10],
      })
      .on("click", () => choose(p))
      .addTo(markers);
  }
  for (const item of logs ? events : ordered) {
    const p = logs ? item.Plane : item,
      row = document.createElement("button");
    row.className = "row" + (selected?.Hex === p.Hex ? " chosen" : "");
    row.classList.toggle("tracked", config.Flights.includes(p.Flight));
    row.innerHTML =
      '<span><b></b><small></small></span><span><strong style="display:inline;font:inherit"></strong><small></small></span>';
    row.querySelector("b").textContent = nameOf(p);
    row.querySelector("small").textContent = [p.Model, p.Reg || p.Hex].join(
      "  ",
    );
    row.querySelector("strong").textContent = logs
      ? apiLabel(item.Kind)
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
  drawDestinationLine();
  renderTimes();
  if (selected) {
    const p = selected;
    $("callsign").textContent = nameOf(p);
    $("detail").textContent =
      `${p.Model || t("Unknown model")} · ${p.Reg || p.Hex}\n${t("Altitude")} ${altitude(p)} · ${p.Speed ?? "—"} kt\n${t("Heading")} ${p.Track ?? "—"}°\n${p.Source}\n${missing ? t("Last seen") : t("Updated")} ${time(p.At)}`;
    $("follow").hidden = !p.Flight || config.Flights.includes(p.Flight);
  }
}
let routeFlight,
  routeExpiry = 0,
  routeController,
  referenceRoute,
  transition;
let destinationPoint, lookup, departureSeen;
function renderTimes() {
  const p = selected;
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
  const notes = [t("Local time")];
  if (times) notes.push("FlightAware");
  if (!on && active && airborne && destinationPoint && p.Speed >= 100) {
    const hours = map.distance(coords(p), destinationPoint) / 1852 / p.Speed;
    if (hours > 0.01 && hours < 24) {
      on = Date.parse(p.At) + hours * 3600000;
      onLabel = "Rough ETA";
      notes.push(t("Direct distance / ground speed"));
    }
  }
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
// Only use the latest ground/air transition in the uninterrupted part of this leg.
function legTransition(points, plane) {
  let later = plane;
  for (let i = points.length - 1; i >= 0; i--) {
    const earlier = points[i];
    if (Date.parse(earlier.At) > Date.parse(plane.At)) continue;
    const gap = Date.parse(later.At) - Date.parse(earlier.At);
    if (
      gap > 300000 ||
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
async function showRoute(plane) {
  const flight = plane?.Flight;
  const key = plane && `${plane.Hex}:${flight}`;
  if (key === routeFlight && Date.now() < routeExpiry) return;
  routeController?.abort();
  if (key !== routeFlight) transition = lookup = departureSeen = null;
  destinationPoint = null;
  referenceRoute = null;
  routeFlight = key;
  routeExpiry = Date.now() + 900000;
  const box = $("route");
  box.hidden = !/^[A-Z]{3}[0-9][A-Z0-9]{0,4}$/.test(flight || "");
  if (box.hidden) return;
  const controller = (routeController = new AbortController());
  box.textContent = t("Looking up airports…");
  try {
    const route = await api("route/" + flight + "?coordinates=1&iata=1", {
      signal: controller.signal,
    });
    if (controller.signal.aborted) return;
    if (!route) {
      box.textContent = t("No airport information available");
      renderRoute();
      return;
    }
    referenceRoute = route;
    renderRoute();
  } catch {
    if (controller.signal.aborted) return;
    routeExpiry = Date.now() + 60000;
    box.textContent = t("Route unavailable. Retrying shortly.");
    renderRoute();
  }
}
function renderRoute() {
  if (!referenceRoute && !transition?.airport && !transition?.departureAirport)
    return;
  const box = $("route");
  let { origin, destination } = referenceRoute || {};
  let note = t("Reference route · ADSBDB");
  if (transition && origin?.position && destination?.position) {
    const nearOrigin = map.distance(transition.point, origin.position) <= 5000;
    const nearDestination =
      map.distance(transition.point, destination.position) <= 5000;
    if (nearOrigin !== nearDestination) {
      if (transition.takeoff !== nearOrigin) {
        [origin, destination] = [destination, origin];
      }
      note = transition.takeoff
        ? t("Departure matched · Destination estimated")
        : t("Arrival matched · Origin estimated");
    } else if (!nearOrigin) {
      origin = destination = null;
    }
  }
  if (!origin || !destination) {
    origin = transition.takeoff
      ? transition.airport
      : transition.departureAirport;
    destination = transition.takeoff ? null : transition.airport;
    note = t("Airport inferred from ground position");
    if (!origin && !destination)
      note = t("No nearby airport matched the ground position.");
  }
  destinationPoint = destination?.position;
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
  credit.textContent = note;
  box.append(credit);
  const number = referenceRoute?.callsign_iata?.match(
    /^([A-Z0-9]{2})(\d{1,4})$/,
  );
  if (number) {
    const link = document.createElement("a");
    link.href = `https://www.flightstats.com/v2/flight-tracker/${number[1]}/${number[2]}`;
    link.target = "_blank";
    link.rel = "noopener noreferrer";
    link.textContent = `${t("Compare route")} · FlightStats ${number[0]} ↗`;
    box.append(link);
  }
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
async function historyLine() {
  const p = selected;
  trail.setLatLngs([]);
  if (!p) return;
  try {
    const points = await api("history/" + p.Hex);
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
    renderTimes();
    renderRoute();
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
    toast(t("Could not load flight path"));
  }
}
function choose(p, follow = false) {
  following = follow ? p.Flight : "";
  selected = p;
  if (p)
    map.setView(coords(p), Math.max(map.getZoom(), 10), { animate: false });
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
        ? !config.Flights.includes(p.Flight)
        : !config.Areas.some(
            (a) => map.distance(coords(p), coords(a)) <= a.Radius * 1852,
          )
    )
      continue;
    const text = `${nameOf(p)} · ${apiLabel(e.Kind)} ${time(p.At)}`;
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
    const changed = JSON.stringify(config?.Areas) !== JSON.stringify(c.Areas);
    if (!config && c.Flights.length === 1) following = c.Flights[0];
    if (following && !c.Flights.includes(following)) {
      following = "";
      selected = null;
    }
    config = c;
    planes = data.planes.sort(
      (a, b) =>
        Number(c.Flights.includes(b.Flight)) -
        Number(c.Flights.includes(a.Flight)),
    );
    events = data.events;
    if (changed) {
      drawAreas();
      home();
    }
    lastState = data;
    renderStatus(data);
    const target = following && planes.find((p) => p.Flight === following);
    if (target) {
      planes = [target, ...planes.filter((p) => p !== target)];
      selected = target;
      map.panTo(coords(target));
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
      }[k];
      return `${k} · ${t(status)}${seconds ? ` · ${seconds}s` : ""}`;
    })
    .join("\n");
  const sky = data.openSky;
  const balance =
    sky.remaining == null
      ? ""
      : ` · ${t("{0} credits left", sky.remaining.toLocaleString(locale))}`;
  const summary = `OpenSky · ${t(sky.status)} · ${data.polling.opensky}s${balance}`;
  $("sources").textContent += "\n" + summary;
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
      const found = planes.some((p) => p.Flight === f);
      const focus = button(
        `◎ ${f} · ${found ? t("Tracking") : t("Waiting for signal")}`,
        () => focusFlight(f),
        `${t("Center map on tracked aircraft")} ${f}`,
      );
      focus.classList.toggle("active", following === f);
      return row(
        focus,
        button(
          t("Stop"),
          () => save({ Flights: config.Flights.filter((v) => v !== f) }),
          `${t("Stop")} ${f}`,
        ),
      );
    }),
  );
  $("settings").disabled = config.Areas.length >= 4;
  $("settings").title = t("Up to 5 callsigns and 4 areas");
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
  home(area);
}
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
    return toast(t("Up to 5 callsigns and 4 areas"));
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
$("track").onsubmit = (e) => {
  e.preventDefault();
  const value = $("flight").value.toUpperCase();
  if (/^[A-Z]{3,4}$/.test(value)) return visitAirport(value);
  trackFlight(value);
};
async function trackFlight(flight) {
  if (!config) return;
  if (!config.Flights.includes(flight)) {
    if (config.Flights.length >= 5)
      return toast(t("Up to 5 callsigns and 4 areas"));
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
  const target = planes.find((p) => p.Flight === flight);
  logs = false;
  if (!target) {
    choose(null);
    following = flight;
    renderMonitors(lastState);
    return toast(
      t(
        "Waiting for signal. The map will follow the aircraft when it returns.",
      ),
    );
  }
  choose(target, true);
}
$("follow").onclick = () => trackFlight(selected.Flight);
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
function fillPolling(values) {
  for (const [name, value] of Object.entries(values))
    $("pollForm").elements.namedItem(name).value = value;
}
$("pollSettings").onclick = () => {
  if (!lastState) return toast(t("Connection error"));
  fillPolling(lastState.polling);
  $("pollDialog").showModal();
};
$("pollDefaults").onclick = () =>
  fillPolling({ adsb: lastState.adsbDefault, airplanes: 12, opensky: 24 });
$("pollCancel").onclick = () => $("pollDialog").close();
$("pollForm").onsubmit = async (e) => {
  e.preventDefault();
  const values = Object.fromEntries(
    Array.from(new FormData(e.currentTarget), ([key, value]) => [
      key,
      Number(value),
    ]),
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
$("keyDialog").onclose = () => {
  $("adsbForm").reset();
  $("keyForm").reset();
  $("skyForm").reset();
};
const keyForms = { adsb: "adsbForm", airplanes: "keyForm", sky: "skyForm" };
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
                      endpoint === "adsb-key" ? "adsbKey" : "apiKey",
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
