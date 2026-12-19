import { test, expect } from "vitest";
import { stackHistory, series } from "./metrics";
test("stack values are additive and stopped VMs retain only disk usage", () => {
  const now = 100000;
  const vm = {
    id: "vm-11",
    created: 1,
    started: 1,
    vcpus: 4,
    ramGiB: 8,
    diskGiB: 40,
  };
  const stopped = { ...vm, id: "vm-12", started: 0 };
  const events = [{ ref: stopped.id, kind: "Stopped", time: now - 1800 }];
  const { times, rows } = stackHistory([vm, stopped], now, "1h", events);
  const [cpu, mem, disk, rx, tx] = series(
    now,
    "1h",
    vm.id,
    [100, 100, 100],
    [vm],
    vm,
    events,
  ).at(-1).v;
  expect(times[120]).toBe(now - 1800);
  const expected = [
    (cpu * 4) / 100,
    (mem * 8) / 100,
    (disk * 40) / 100,
    rx + tx,
  ];
  rows.forEach(({ layers, total }, i) => {
    expect(layers[0].values.at(-1)).toBeCloseTo(expected[i]);
    expect(layers[1].bottom).toEqual(layers[0].top);
    expect(total[0]).toBeCloseTo(layers[0].values[0] + layers[1].values[0]);
    expect(layers[1].values[119]).toBeGreaterThan(0);
    if (i === 2) expect(total.at(-1)).toBeGreaterThan(expected[i]);
    else expect(total.at(-1)).toBeCloseTo(expected[i]);
  });
});
