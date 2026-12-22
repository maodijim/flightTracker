// Scan local files in bounded chunks. Only matching compressed traces leave the browser.
let cancelled = false,
  processed = 0,
  saved = 0,
  invalid = 0,
  percent = 0,
  date,
  lastUpdate = 0;
const badArchive = "Invalid or incomplete archive";
let pending = [],
  bytes = 0,
  existing = 0;
function report(status, detail = "") {
  if (!status && Date.now() - lastUpdate < 150) return;
  lastUpdate = Date.now();
  postMessage({
    percent,
    processed: processed - pending.length,
    saved,
    existing,
    invalid,
    date,
    status,
    detail,
  });
}
function inside([, lat, lon], { Lat, Lon, Radius }) {
  if (!Number.isFinite(lat) || !Number.isFinite(lon)) return false;
  const rad = Math.PI / 180;
  const a =
    Math.sin(((lat - Lat) * rad) / 2) ** 2 +
    Math.cos(lat * rad) *
      Math.cos(Lat * rad) *
      Math.sin(((lon - Lon) * rad) / 2) ** 2;
  return a <= Math.sin((Radius * 1852) / (2 * 6371000)) ** 2;
}
async function readTrace(blob) {
  const reader = blob
    .stream()
    .pipeThrough(new DecompressionStream("gzip"))
    .getReader();
  let size = 0;
  const chunks = [];
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    size += value.length;
    if (size > 32 * 1024 * 1024) {
      await reader.cancel();
      throw Error();
    }
    chunks.push(value);
  }
  return JSON.parse(await new Blob(chunks).text());
}
async function processTrace(blob, hex, job) {
  if (blob.size > 8388608) {
    invalid++;
    return;
  }
  if (!hex || !date || job.scope === "tracked" || job.scope === "areas") {
    try {
      const d = await readTrace(blob);
      hex ||= d.icao.toLowerCase();
      if (!/^~?[a-f0-9]{6}$/.test(hex) || !d.trace.length) throw Error();
      date ||= new Date(d.timestamp * 1000).toISOString().slice(0, 10);
      if (
        job.scope === "tracked" &&
        !job.flights.includes("@" + hex.toUpperCase()) &&
        !d.trace.some((p) =>
          job.flights.includes(p[8]?.flight?.trim().toUpperCase()),
        )
      )
        return;
      if (
        job.scope === "areas" &&
        !d.trace.some((p) => job.areas.some((a) => inside(p, a)))
      )
        return;
    } catch {
      invalid++;
      return;
    }
  }
  if (cancelled || (job.hex && hex !== job.hex)) return;
  if (bytes + blob.size > 8388608) await flush();
  pending.push({ hex, blob });
  bytes += blob.size;
}
async function flush() {
  if (!pending.length || cancelled) return;
  const body = new FormData();
  for (const item of pending)
    body.append(item.hex, item.blob, item.hex + ".gz");
  for (let attempt = 0; attempt < 4 && !cancelled; attempt++) {
    let res;
    try {
      res = await fetch("/api/imports", {
        method: "POST",
        body,
        signal: AbortSignal.timeout(30000),
      });
      if (!res.ok) throw Error(`HTTP ${res.status}`);
      const counts = await res.json();
      if (counts.saved + counts.existing + counts.invalid !== pending.length)
        throw Error("Incomplete response");
      saved += counts.saved;
      existing += counts.existing;
      invalid += counts.invalid;
      pending = [];
      bytes = 0;
      return;
    } catch (err) {
      const msg = `${pending[0].hex} … ${pending.at(-1).hex}: ${err.message}`;
      if (attempt === 3 || [400, 403, 404, 413].includes(res?.status))
        throw Error(msg);
      lastUpdate = 0;
      report(null, `${msg} · ${attempt + 1}/3`);
      await new Promise((resolve) => setTimeout(resolve, 500 * 2 ** attempt));
    }
  }
}
async function scan(job) {
  const { files, hex } = job;
  files.sort((a, b) => a.name.localeCompare(b.name));
  if (files.length === 1 && /\.(json|gz)$/i.test(files[0].name)) {
    await processTrace(files[0], null, job);
    processed++;
    return;
  }
  if (files.length > 1 || !files[0].name.endsWith(".tar")) {
    const prefix = files[0].name.slice(0, -2);
    if (
      !prefix.endsWith(".tar.") ||
      files.some(
        (f, i) =>
          f.name !==
          prefix + String.fromCharCode(97 + Math.floor(i / 26), 97 + (i % 26)),
      )
    )
      throw badArchive;
  }
  const tar = new Blob(files),
    decoder = new TextDecoder();
  let base = -1,
    block;
  for (let pos = 0; pos + 512 <= tar.size;) {
    if (cancelled) return;
    percent = Math.floor((pos / tar.size) * 100);
    report();
    if (base < 0 || pos >= base + block.length) {
      base = pos;
      block = new Uint8Array(await tar.slice(pos, pos + 4194304).arrayBuffer());
    }
    const h = block.subarray(pos - base, pos - base + 512);
    if (!h[0]) {
      if (!processed) throw badArchive;
      return;
    }
    const name = decoder.decode(h.subarray(0, 100)).split("\0")[0];
    const size = parseInt(decoder.decode(h.subarray(124, 136)), 8);
    if (!Number.isSafeInteger(size) || size < 0 || pos + 512 + size > tar.size)
      throw badArchive;
    pos += 512;
    const id = name.match(/(?:^|\/)trace_full_(~?[a-f0-9]{6})\.json$/)?.[1];
    if (id) {
      if (!hex || id === hex)
        await processTrace(tar.slice(pos, pos + size), id, job);
      processed++;
      if (pending.length >= 16) await flush();
      if (hex && pending.length) return;
    }
    pos += Math.ceil(size / 512) * 512;
  }
  throw badArchive;
}
self.onmessage = async ({ data }) => {
  if (data === "cancel") {
    cancelled = true;
    return;
  }
  try {
    await scan(data);
    await flush();
    if (!cancelled) percent = 100;
    report(
      cancelled
        ? "Import cancelled"
        : saved || existing
          ? "Import complete"
          : invalid
            ? "Import failed"
            : "Aircraft not found",
    );
  } catch (err) {
    report(err === badArchive ? badArchive : "Import failed", err.message);
  }
};
