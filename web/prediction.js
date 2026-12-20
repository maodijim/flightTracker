// Display only. Always integrate from the last measured fix, never a previous estimate.
function predictPosition(p, destination, now = Date.now()) {
  const minutes = (now - Date.parse(p.At)) / 60000;
  if (
    !Number.isFinite(minutes) || minutes < 1 ||
    p.Ground !== false ||
    !(p.Speed >= 100 && p.Speed <= 750) ||
    !Number.isFinite(p.Track) ||
    p.Track < 0 ||
    p.Track > 360 ||
    !(p.Alt >= 3000)
  )
    return null;
  const rad = Math.PI / 180,
    radius = 6371000 / 1852;
  let lat = p.Lat * rad,
    lon = p.Lon * rad,
    heading = p.Track * rad;
  const path = [[p.Lat, p.Lon]];
  let routed = false;
  for (let elapsed = 0; elapsed < minutes; elapsed += 2) {
    const step = Math.min(2, minutes - elapsed);
    const angle = (p.Speed * step) / 60 / radius;
    if (destination) {
      const end = destination[0] * rad,
        delta = destination[1] * rad - lon;
      const x =
        Math.cos(lat) * Math.sin(end) -
        Math.sin(lat) * Math.cos(end) * Math.cos(delta);
      const y = Math.sin(delta) * Math.cos(end);
      const bearing = Math.atan2(y, x);
      if (!elapsed) routed = Math.cos(bearing - heading) >= 0.5;
      if (routed) {
        const distance = Math.atan2(
          Math.hypot(x, y),
          Math.sin(lat) * Math.sin(end) +
            Math.cos(lat) * Math.cos(end) * Math.cos(delta),
        );
        // Clip the final step to the remaining arc, including date-line crossings.
        if (distance <= angle + 1e-12) {
          const endLon = destination[1] + 360 * Math.round((lon / rad - destination[1]) / 360);
          path.push([destination[0], endLon]);
          return {
            Lat: destination[0], Lon: endLon, Track: bearing / rad, path,
            stopped: true, minutes: Math.floor(minutes),
            nm: Math.round(p.Speed * elapsed / 60 + distance * radius),
          };
        }
        const turn = bearing - heading;
        heading +=
          Math.atan2(Math.sin(turn), Math.cos(turn)) *
          Math.min(1, elapsed / 20);
      }
    }
    if (minutes > 30 && !routed)
      return null;
    const next = Math.asin(
      Math.sin(lat) * Math.cos(angle) +
        Math.cos(lat) * Math.sin(angle) * Math.cos(heading),
    );
    lon += Math.atan2(
      Math.sin(heading) * Math.sin(angle) * Math.cos(lat),
      Math.cos(angle) - Math.sin(lat) * Math.sin(next),
    );
    lat = next;
    if (Math.abs(lat / rad) > 85) return null;
    path.push([lat / rad, lon / rad]);
  }
  return {
    Lat: lat / rad,
    Lon: lon / rad,
    Track: heading / rad,
    path,
    minutes: Math.floor(minutes),
    nm: Math.round((p.Speed * minutes) / 60),
    routed,
  };
}
