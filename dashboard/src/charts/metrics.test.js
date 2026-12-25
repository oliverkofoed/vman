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

test("Other is the balance at each host peak, including during zoom", () => {
  const guest = {
    id: "vm-1",
    started: 1,
    history: { 15: [[9000, 10, 30, 20, 7, 5, 0, 0, 1, 1, 5]] },
  };
  const host = [
    [{ t: 9000, total: 6, capacity: 16, parts: { "vm-1": 2 } }],
    [{ t: 9000, total: 20, capacity: 32, parts: { "vm-1": 4 } }],
    [{ t: 9000, total: 70, capacity: 100, parts: { "vm-1": 25 } }],
  ];
  const { rows, times } = stackHistory(
    [guest],
    9000,
    "1h",
    [],
    [220, 240],
    host,
  );
  expect(times).toHaveLength(21);
  expect(rows.map((r) => r.total.at(-1))).toEqual([6, 20, 70, 12]);
  expect(rows.map((r) => r.layers.at(-1).bottom.at(-1))).toEqual([
    4, 16, 45, 0,
  ]);
  expect(rows[2].capacity).toBe(100);
  const zoomed = stackHistory([guest], 9000, "1h", [], [0, 10], host);
  const vmsOnly = stackHistory([guest], 9000, "1h", [], null, host, false);
  for (const view of [zoomed, vmsOnly]) {
    expect(view.rows.map((r) => r.capacity)).toEqual([16, 32, 100, undefined]);
  }
  expect(vmsOnly.rows.map((r) => r.total.at(-1))).toEqual([1, 1, 5, 12]);
  expect(rows[0].layers[0].values[0]).toBeNull();
  expect(rows[3].layers).toHaveLength(1);
  expect(
    stackHistory([guest], 9000, "1h", []).rows.map((r) => r.total.at(-1)),
  ).toEqual([1, 1, 5, 12]);
});

test("host charts support empty servers and avoid double counting shared storage", () => {
  const host = [
    null,
    null,
    [{ t: 9000, capacity: 90, total: 6, parts: { a: 8, b: 4 } }],
  ];
  const { rows, times } = stackHistory([], 9000, "1h", [], null, host);
  expect(times.at(-1)).toBe(9000);
  expect(rows[2].layers[0].values.at(-1)).toBe(6);
  const vms = ["a", "b"].map((id) => ({ id, history: {} }));
  const storage = stackHistory(vms, 9000, "1h", [], null, host).rows[2];
  expect(storage.layers.map((l) => l.values.at(-1))).toEqual([0, 4, 2]);
  expect(storage.total.at(-1)).toBe(6);
});
