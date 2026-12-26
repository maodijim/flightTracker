(() => {
  const panel = document.createElement('details');
  panel.className = 'weather-panel';
  panel.innerHTML = `<summary aria-label="Weather">☁<span> Weather</span></summary>
    <label><input type="checkbox"> Rain radar</label><small></small>
    <label><input type="checkbox"> Surface conditions</label><small></small>
    <label><input type="checkbox"> Airport METAR</label><small></small>`;
  L.DomEvent.disableClickPropagation(panel);
  L.DomEvent.disableScrollPropagation(panel);
  $('basemap').before(panel);
  document.addEventListener('pointerdown', e => {
    if (!panel.contains(e.target)) panel.open = false;
  });
  map.createPane('rainRadar');
  map.createPane('weather').style.zIndex = 450;

  async function json(url, signal) {
    const response = await fetch(url, { signal });
    if (!response.ok) throw Error(response.status);
    return response.json();
  }

  async function radar(group, signal, status) {
    const data = await json('/api/weather/frames', signal);
    return showRadar(group, signal, status, data.radar.past.at(-1));
  }

  function showRadar(group, signal, status, frame) {
    if (frame.tiles) {
      for (const [x,y,z=7] of frame.tiles) {
        const corner = (a,b) => map.unproject([256*a,256*b],z);
        L.imageOverlay(`/api/weather/radar/${frame.time}/${x}/${y}?z=${z}`,
          [corner(x,y),corner(x+1,y+1)], {pane:'rainRadar',attribution:'RainViewer'})
          .on('error', () => { if (!signal.aborted) status.textContent = 'Archived tile unavailable'; })
          .addTo(group);
      }
      return `${new Date(frame.time*1000).toISOString().slice(11,16)} UTC · local archive`;
    }
    const layer = L.tileLayer(`/api/weather/tiles/${frame.path.split('/').at(-1)}/{z}/{x}/{y}`, {
      maxNativeZoom: 7, maxZoom: 19, pane: 'rainRadar',
      attribution: '<a href="https://www.rainviewer.com/">RainViewer</a>',
    });
    layer.on('tileerror', () => {
      if (!signal.aborted && group.hasLayer(layer)) status.textContent = 'Some radar tiles unavailable';
    });
    group.clearLayers().addLayer(layer);
    return new Date(frame.time * 1000).toISOString().slice(11, 16) + ' UTC';
  }

  async function surface(group, signal) {
    const size = map.getSize();
    const points = [];
    for (const x of [0.2, 0.5, 0.8]) {
      for (const y of [0.25, 0.5, 0.75]) {
        points.push(map.containerPointToLatLng([size.x*x, size.y*y]));
      }
    }
    const query = new URLSearchParams({
      latitude: points.map(p => p.lat.toFixed(4)).join(','),
      longitude: points.map(p => p.wrap().lng.toFixed(4)).join(','),
      current: 'temperature_2m,wind_speed_10m,wind_direction_10m,cloud_cover,visibility',
    });
    const rows = await json(`/api/weather/surface?${query}`, signal);
    group.clearLayers();
    rows.forEach(({ current: c }, i) => {
      if (!Number.isFinite(c.temperature_2m)) return;
      const label = document.createElement('div');
      label.textContent = `${Math.round(c.temperature_2m)}°C`;
      if (Number.isFinite(c.wind_direction_10m)) {
        const arrow = document.createElement('span');
        arrow.textContent = '↑';
        arrow.style.transform = `rotate(${c.wind_direction_10m + 180}deg)`;
        label.append(arrow);
      }
      const popup = document.createElement('div');
      popup.textContent = `${c.time} UTC · Wind ${c.wind_speed_10m} km/h from ${c.wind_direction_10m}° · Cloud ${c.cloud_cover}% · Visibility ${c.visibility} m`;
      const icon = L.divIcon({ className: 'weather-reading', html: label, iconSize: [64, 24] });
      L.marker(points[i], { icon, pane: 'weather' }).bindPopup(popup).addTo(group);
    });
    return 'Tap a reading for details';
  }

  async function airports(group, signal) {
    const bounds = map.getBounds();
    const sw = bounds.getSouthWest().wrap(), ne = bounds.getNorthEast().wrap();
    group.clearLayers();
    if (map.getZoom() < 6 || sw.lng >= ne.lng) return 'Zoom in or recenter for reports';
    const box = [sw.lat, sw.lng, ne.lat, ne.lng].map(n => n.toFixed(6)).join(',');
    const reports = await json(`/api/weather/metar?bbox=${box}`, signal);
    const colors = { VFR: '#15803d', MVFR: '#2563eb', IFR: '#dc2626', LIFR: '#c026d3' };
    for (const report of reports) {
      if (!Number.isFinite(report.lat) || !Number.isFinite(report.lon)) continue;
      const popup = document.createElement('div');
      popup.textContent = `${report.fltCat || 'Unknown'} · ${report.rawOb}`;
      L.circleMarker([report.lat, report.lon + bounds.getWest() - sw.lng], {
        pane: 'weather', radius: 9, weight: 2, color: 'white', fillOpacity: 0.9,
        fillColor: colors[report.fltCat] || '#64748b',
      }).bindPopup(popup).addTo(group);
    }
    return `${reports.length} reports`;
  }

  const credits = ['', '<a href="https://open-meteo.com/">Open-Meteo</a>', 'AviationWeather.gov'];
  let replaying = false;
  const radarInput = panel.querySelector('input');
  const radarStatus = radarInput.parentElement.nextElementSibling;
  const replayRadar = L.layerGroup();
  let radarRequest, frames, radarPath, refreshRadar, radarHour;
  function syncRadar() {
    if (!frames || !replaying || !radarInput.checked) return;
    const image = frames.findLast(f => f.time*1000 <= frame.time && frame.time-f.time*1000 < 900000);
    if (image?.path === radarPath) return;
    radarPath = image?.path;
    replayRadar.clearLayers();
    radarStatus.textContent = image ? showRadar(replayRadar, radarRequest.signal, radarStatus, image)
      : 'No archived radar for this time';
  }
  async function loadReplayRadar() {
    clearTimeout(refreshRadar);
    radarRequest?.abort();
    frames = radarPath = null;
    replayRadar.clearLayers().remove();
    if (!replaying || !radarInput.checked) return;
    radarHour = Math.floor(frame.time/3600000)*3600000;
    replayRadar.addTo(map);
    radarStatus.textContent = 'Loading radar…';
    radarRequest = new AbortController();
    const {signal} = radarRequest;
    try {
      const saved = await json(`/api/weather/radar?start=${new Date(radarHour).toISOString()}`,signal);
      if (signal.aborted) return;
      frames = saved.map(f => ({...f,path:`local-${f.time}`}));
      syncRadar();
      if (radarHour + 10800000 >= Date.now()) {
        const data = await json('/api/weather/frames',signal).catch(() => null);
        if (signal.aborted) return;
        if (data) {
          const merged = new Map(data.radar.past.map(f => [f.time,f]));
          for (const f of frames) merged.set(f.time,f);
          frames = [...merged.values()].sort((a,b) => a.time-b.time);
          syncRadar();
        }
      }
    } catch {
      if (!signal.aborted) radarStatus.textContent = 'Replay radar unavailable';
    }
    if (!signal.aborted) refreshRadar = setTimeout(loadReplayRadar, 600000);
  }
  const liveControls = [];
  const layerInputs = [...panel.querySelectorAll('input')];
  const layerKeys = ['radar', 'surface', 'metar'];
  const changed = new Set();
  layerInputs.forEach((input, i) => {
    let pending = Promise.resolve();
    input.addEventListener('change', () => {
      changed.add(input);
      const body = JSON.stringify({layer:layerKeys[i], enabled:input.checked});
      pending = pending.then(async () => {
        const res = await fetch('/api/weather/layers', {
          method:'PUT', headers:{'Content-Type':'application/json'}, body, keepalive:true,
        });
        if (!res.ok) throw Error();
      }).catch(() => toast(t('Could not save weather layer')));
    });
    const load = [radar, surface, airports][i];
    const group = L.layerGroup([], { attribution: credits[i] });
    const status = input.parentElement.nextElementSibling;
    let request, timer;
    function schedule(delay) {
      clearTimeout(timer);
      request?.abort();
      if (!input.checked || replaying) return;
      timer = setTimeout(async () => {
        request = new AbortController();
        const { signal } = request;
        status.textContent = 'Loading…';
        try {
          const message = await load(group, signal, status);
          if (!signal.aborted) status.textContent = message;
        } catch {
          if (signal.aborted) return;
          group.clearLayers();
          status.textContent = 'Unavailable · retrying later';
        }
        if (!signal.aborted) scheduleRefresh();
      }, delay);
    }
    function scheduleRefresh() {
      timer = setTimeout(() => schedule(0), [10, 15, 5][i] * 60000);
    }
    if (i) map.on('moveend', () => schedule(2000));
    input.onchange = () => {
      if (input.checked && !replaying) group.addTo(map);
      else {
        group.clearLayers().remove();
        status.textContent = '';
      }
      schedule(0);
      if (!i) loadReplayRadar();
    };
    liveControls.push(() => {
      input.disabled = replaying && i !== 0;
      input.onchange();
    });
  });

  json('/api/weather/layers').then(saved => {
    layerInputs.forEach((input, i) => {
      if (changed.has(input)) return;
      input.checked = !!saved[layerKeys[i]];
      if (input.checked) input.onchange();
    });
  }).catch(() => toast(t('Could not load weather layers')));

  panel.insertAdjacentHTML('beforeend', `<label><input type="checkbox" disabled> Record weather</label>
    <small>Surface and radar</small>`);
  const menu = document.createElement('div');
  menu.className = 'weather-menu';
  menu.append(...panel.querySelectorAll('label,small'));
  panel.append(menu);
  const record = panel.querySelector('label:last-of-type input');
  const info = record.parentElement.nextElementSibling;
  async function setting(save) {
    record.disabled = true;
    try {
      const res = await fetch('/api/weather/record', save ? {
        method: 'PUT', headers: {'Content-Type':'application/json'}, body: JSON.stringify(record.checked),
      } : {});
      if (!res.ok) throw Error();
      const {enabled,last} = await res.json();
      record.checked = enabled;
      info.textContent = enabled && last ? `Last saved ${recordedTime(last)}` : 'Surface and radar';
    } catch {
      if (save) record.checked = !record.checked;
      info.textContent = 'Recording setting unavailable';
    } finally { record.disabled = false; }
  }
  record.onchange = () => setting(true);
  panel.ontoggle = () => { if (panel.open && !record.disabled) setting(false); };
  setting(false);

  const form = $('weatherLimits');
  const groups = [
    ['Open-Meteo', ['SurfaceMinutes','Recording interval (min)',5,60], ['SampleBudget','Locations per day',1,10000]],
    ['RainViewer', ['RadarMinutes','Radar check interval (min)',5,30], ['DelayMS','Tile delay (ms)',500,5000], ['TileBudget','Tiles per day',1,50000]],
    ['Radar recording coverage', ['Areas','Monitored areas'], ['AreaNM','Area radius (NM)',1,250], ['Aircraft','Tracked aircraft'], ['AircraftNM','Aircraft radius (NM)',1,250], ['Zoom','Archive zoom (4–7)',4,7], ['MaxTiles','Maximum tiles per frame',1,100]],
    ['METAR', ['METARMinute','Requests per minute',1,100], ['CacheMinutes','Shared cache (min)',1,60]],
  ];
  async function limits(save) {
    const button = form.querySelector('button');
    const status = $('weatherLimitsStatus');
    const values = Object.fromEntries([...form.querySelectorAll('input')].map(i => [i.name,i.type==='checkbox'?i.checked:i.valueAsNumber]));
    button.disabled = true;
    status.textContent = '';
    try {
      const res = await fetch('/api/weather/limits',save ? {method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify(values)} : {});
      if (!res.ok) throw Error();
      const {policy,usage} = await res.json();
      $('weatherUsage').textContent = `${t('Today (UTC)')} · Open-Meteo ${usage.samples||0} / ${policy.SampleBudget}\nRainViewer ${usage.tiles||0} / ${policy.TileBudget}`;
      $('weatherFields').innerHTML = groups.map(([title,...fields]) => `<fieldset><legend>${t(title)}</legend>${fields.map(([key,label,min,max]) =>
        `<label><span>${t(label)}</span><input name="${key}" ${min ? `type="number" min="${min}" max="${max}" required` : 'type="checkbox"'}></label>`).join('')}</fieldset>`).join('');
      for (const input of form.querySelectorAll('input')) {
        input[input.type==='checkbox'?'checked':'value'] = policy[input.name];
      }
      if (save) status.textContent = t('Saved');
    } catch { status.textContent = t('Weather settings unavailable'); }
    finally { button.disabled = !form.querySelector('input'); }
  }
  $('weatherSettings').ontoggle = () => { if ($('weatherSettings').open) limits(false); };
  form.onsubmit = e => { e.preventDefault(); limits(true); };

  const history = L.layerGroup([], { attribution: credits[1] });
  const line = document.createElement('small');
  $('frameInfo').after(line);
  const radarLine = document.createElement('small');
  line.after(radarLine);
  radarLine.style.display = 'block';
  new MutationObserver(() => {
    radarLine.textContent = replaying && radarInput.checked ? `Radar · ${radarStatus.textContent}` : '';
  }).observe(radarStatus, {childList:true});
  line.style.display = 'block';
  let hour, request, rows, frame, displayed;
  function drawHistory() {
    const row = rows.find(r => r.at <= frame.time && frame.time-r.at <= 900000);
    if (displayed !== row) {
      history.clearLayers();
      displayed = row;
      for (const {Lat,Lon,current:c} of row?.samples || []) {
        if (!c) continue;
        const popup = document.createElement('div');
        popup.textContent = `${c.time} UTC · ${c.temperature_2m}°C · Wind ${c.wind_speed_10m} km/h from ${c.wind_direction_10m}° · Cloud ${c.cloud_cover}% · Visibility ${c.visibility} m · Precipitation ${c.precipitation} mm`;
        L.circleMarker([Lat,Lon], {pane:'weather', radius:7, color:'#fff', weight:1,
          fillColor:c.precipitation > 0 ? '#3572ed' : '#009a99', fillOpacity:0.85})
          .bindPopup(popup).addTo(history);
      }
    }
    let nearest, distance = 100000;
    for (const sample of row?.samples || []) {
      const d = map.distance(frame.position,[sample.Lat,sample.Lon]);
      if (sample.current && d <= distance) { nearest = sample.current; distance = d; }
    }
    line.textContent = nearest ? `Surface · ${recordedTime(row.at)} · ${Math.round(distance/1000)} km away · ${nearest.temperature_2m}°C · Wind ${nearest.wind_speed_10m} km/h · ${nearest.precipitation} mm` : 'No nearby recorded weather';
  }
  map.on('weatherframe', async event => {
    if (!Number.isFinite(event.time)) return;
    frame = event;
    if (replaying && radarInput.checked && Math.floor(frame.time/3600000)*3600000 !== radarHour) loadReplayRadar();
    else syncRadar();
    if (!replaying) {
      replaying = true;
      liveControls.forEach(update => update());
      history.addTo(map);
    }
    const start = Math.floor(event.time/3600000)*3600000;
    if (hour === start) {
      if (rows) drawHistory();
      return;
    }
    hour = start;
    rows = displayed = null;
    history.clearLayers();
    line.textContent = 'Loading recorded weather…';
    request?.abort();
    request = new AbortController();
    const {signal} = request;
    try {
      const data = await json(`/api/weather/history?start=${new Date(start).toISOString()}`,signal);
      if (signal.aborted) return;
      rows = data.map(row => ({...row, at:Date.parse(row.observed)}));
      drawHistory();
    } catch {
      if (!signal.aborted) line.textContent = 'Weather history unavailable';
    }
  });
  map.on('weatherstop', () => {
    if (!replaying) return;
    request?.abort();
    replaying = false;
    radarLine.textContent = '';
    history.clearLayers().remove();
    hour = rows = displayed = null;
    line.textContent = '';
    liveControls.forEach(update => update());
  });
})();
