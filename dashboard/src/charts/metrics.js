export const ranges = {
  "1h": 3600,
  "24h": 86400,
  "7d": 604800,
  "30d": 2592000,
};
export const clock = (t, r) =>
  new Date(t * 1000).toLocaleString(
    "en-GB",
    ranges[r] <= 86400
      ? { hour: "2-digit", minute: "2-digit" }
      : { month: "short", day: "numeric" },
  );
function random(n) {
  const k = Math.sin(n * 171.447 + 93.51) * 13891.731;
  return k - Math.floor(k);
}
export const clamp = (x, min = 0, max = 100) => Math.min(max, Math.max(min, x));
function noise(x, seed) {
  const i = Math.floor(x);
  return (1 - x + i) * random(i + seed) + (x - i) * random(i + 1 + seed);
}
export function series(now, r, scope, usage, vms, vm, events, n = 240) {
  const span = ranges[r],
    step = span / n;
  if (vm?.history) {
    const interval = span / 240;
    const points = vm.history[interval] || [];
    const anchor = Math.floor(now / interval) * interval;
    const buckets = new Map();
    for (const [stamp, ...values] of points) {
      const index = Math.ceil((stamp - anchor + span) / step);
      if (index < 0 || index > n) continue;
      const prev = buckets.get(index);
      buckets.set(
        index,
        prev ? values.map((v, i) => Math.max(v, prev[i])) : values,
      );
    }
    let disk = 0,
      used = 0;
    return Array.from({ length: n + 1 }, (_, i) => {
      const t = anchor - span + i * step;
      const measured = buckets.get(i);
      if (measured) {
        disk = measured[2];
        used = measured[9] ?? (disk * vm.diskGiB) / 100;
      }
      const v =
        measured ??
        (i === n && vm.started && points.at(-1)?.[0] >= anchor - interval
          ? points.at(-1).slice(1)
          : [0, 0, disk, 0, 0, 0, 0, 0, 0, used]);
      return {
        t,
        v: i === n && !vm.started ? [0, 0, disk, 0, 0, 0, 0, 0, 0, used] : v,
      };
    });
  }
  const seed = [...scope].reduce(
    (s, c) => (s * 31 + c.charCodeAt(0)) % 100003,
    0,
  );
  const marks = vm
    ? events
        .filter(
          (e) =>
            e.ref === vm.id &&
            ["Stopped", "Started", "Created", "Rebooted"].includes(e.kind),
        )
        .reverse()
        .sort((a, b) => a.time - b.time)
    : [];
  return Array.from({ length: n + 1 }, (_, i) => {
    const t = now - span + step * i;
    const sample = (k) => random(Math.floor(t / 15) + seed + k);
    const level = (d, k) => noise(t / (360 * d), k + seed);
    const previous = marks.findLast((m) => m.time <= t);
    const active = vm
      ? t >= vm.created &&
        (previous
          ? previous.kind !== "Stopped"
          : Boolean(vm.started && t >= vm.started) ||
            marks[0]?.kind === "Stopped")
      : vms.some((v) => v.started);
    const cpu = active
      ? clamp(
          (0.14 +
            level(17, 1) * 0.52 +
            level(4, 9) * 0.21 +
            sample(5) * 0.19 +
            sample(1) ** 12 * 0.28) *
            usage[0],
          0,
          98,
        )
      : 0;
    const ram = active
      ? clamp(
          (0.69 +
            0.14 * level(44, 11) +
            0.09 * level(8, 18) +
            0.035 * sample(3)) *
            usage[1],
        )
      : 0;
    const disk =
      vm && vm.created > t
        ? 0
        : usage[2] *
          (0.59 +
            0.11 *
              Math.min(1, (vm ? t - vm.created : t - now + 2592000) / 2592000) +
            0.025 * level(12, 5));
    const net = active
      ? 8 + cpu * 1.6 * level(6, 23) + 65 * sample(14) ** 4
      : 0;
    return {
      t,
      v: [
        cpu,
        ram,
        disk,
        net,
        net * (0.25 + 0.35 * sample(32)),
        net * level(4, 15) * 0.64,
        net * level(9, 43) * 0.38,
      ],
    };
  });
}

// A VM reports its own utilization. Convert it to additive units before stacking.
export function vmHistory(vm, now, range, events, intervals) {
  return series(
    now,
    range,
    vm.id,
    [100, 100, 100],
    [vm],
    vm,
    events,
    intervals,
  ).map(({ t, v }) => ({
    t,
    values:
      vm.deleted &&
      (t >= vm.deleted ||
        (vm.deleted <= now &&
          t ===
            Math.floor(now / (ranges[range] / 240)) * (ranges[range] / 240)))
        ? [0, 0, 0, 0]
        : [
            v[7] ?? (v[0] * vm.vcpus) / 100,
            v[8] ?? (v[1] * vm.ramGiB) / 100,
            v[9] ?? (v[2] * vm.diskGiB) / 100,
            v[3] + v[4],
          ],
  }));
}

export const other = { id: "host-other", name: "Other" };

export function stackHistory(
  machines,
  now,
  range,
  events,
  zoom,
  host,
  includeHost = true,
) {
  const step = ranges[range] / 240;
  const anchor = Math.floor(now / step) * step;
  const trim = (points) =>
    points.slice(zoom?.[0] ?? 0, zoom ? zoom[1] + 1 : undefined);
  const samples = machines.map((vm) => ({
    vm,
    points: trim(vmHistory(vm, now, range, events)),
  }));
  const times =
    samples[0]?.points.map((point) => point.t) ??
    trim(Array.from({ length: 241 }, (_, i) => anchor - (240 - i) * step));
  const rows = Array.from({ length: 4 }, (_, metric) => {
    const layers = samples.map(({ vm, points }) => ({
      vm,
      values: points.map((p) => p.values[metric]),
    }));
    // Keep the latest measured capacity even when zooming or hiding Other.
    const readings = Array.isArray(host) ? host[metric] : null;
    const capacity = readings?.at(-1)?.capacity;
    if (includeHost && host && metric < 3) {
      const points = new Map((readings || []).map((p) => [p.t, p]));
      const values = times.map((t, i) => {
        if (host === "preview")
          return [2, 24, 540][metric] * (1 + 0.3 * noise(t / 600, metric + 89));
        // A refresh can land just before the first reading of a new bucket.
        const point =
          points.get(t) ??
          (t === anchor && now - t < 15 ? points.get(t - step) : null);
        if (!point) return null; // retain guest history from before host monitoring
        let assigned = 0;
        for (const layer of layers) {
          const value = point.parts[layer.vm.id] ?? 0;
          layer.values[i] = value;
          assigned += value;
        }
        // Shared extents and resident pages may be counted in multiple guests.
        // Never stack more than the independently measured machine total.
        if (assigned > point.total) {
          for (const layer of layers) layer.values[i] *= point.total / assigned;
        }
        return Math.max(0, point.total - assigned);
      });
      layers.unshift({ vm: other, values });
    }
    let total = times.map(() => 0);
    for (const layer of layers) {
      layer.bottom = total;
      total = layer.values.map((value, i) => (value ?? 0) + total[i]);
      layer.top = total;
    }
    return { total, layers, capacity };
  });
  return { times, rows };
}
