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

test("live charts use the same measured buckets and never synthesize missing data", () => {
  const vm = {
    id: "vm-abc",
    created: 1,
    started: 1,
    vcpus: 4,
    ramGiB: 8,
    diskGiB: 40,
    history: { 15: [[9000, 25, 50, 5, 10, 20, 1, 2]] },
  };
  const { rows } = stackHistory([vm], 9000, "1h", []);
  expect(rows.map((r) => r.total.at(-1))).toEqual([1, 4, 2, 30]);
  expect(rows.map((r) => r.total.at(-2))).toEqual([0, 0, 0, 0]);
  expect(
    series(9000, "1h", "vm-abc", [], [vm], vm, []).at(-1).v.slice(5),
  ).toEqual([1, 2]);
});
test("archived charts keep absolute samples and stop carrying disk at deletion", () => {
  const vm = {
    id: "vm-archived",
    vcpus: 4,
    ramGiB: 8,
    diskGiB: 40,
    created: 1000,
    deleted: 8985,
    history: { 15: [[8955, 50, 50, 50, 1, 2, 0, 0, 1, 2, 5]] },
  };
  const { rows } = stackHistory([vm], 9000, "1h", []);
  expect(rows.map((r) => r.total.at(-4))).toEqual([1, 2, 5, 3]);
  expect(rows.map((r) => r.total.at(-3))).toEqual([0, 0, 5, 0]);
  expect(rows.map((r) => r.total.at(-2))).toEqual([0, 0, 0, 0]);
  expect(rows.map((r) => r.total.at(-1))).toEqual([0, 0, 0, 0]);
});
