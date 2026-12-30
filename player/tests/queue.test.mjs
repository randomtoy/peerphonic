import test from "node:test";
import assert from "node:assert/strict";
import { queueParams, queueWriter, restore } from "../src/queue.ts";

const tracks = ["a", "b", "a"].map((id) => ({ id, title: id }));
const saved = {
  entry: tracks,
  current: "a",
  position: 17261,
  changedBy: "peerphonic-player",
};

test("restore keeps duplicates, reads milliseconds and checks the local occurrence hint", () => {
  const queue = restore(saved, 2);
  assert.deepEqual(queue, { tracks, index: 2, seconds: 17.261 });
  assert.deepEqual(queueParams(queue), {
    id: ["a", "b", "a"],
    current: "a",
    position: "17261",
  });
  assert.equal(restore(saved, 1).index, 0);
  assert.equal(restore({ ...saved, changedBy: "another-client" }, 2).index, 0);
});

test("a cleared or missing current song never resumes at an unrelated position", () => {
  assert.equal(restore({ entry: [] }), undefined);
  assert.deepEqual(restore({ ...saved, current: "gone" }), {
    tracks,
    index: 0,
    seconds: 0,
  });
  assert.equal(restore({ ...saved, position: undefined }).seconds, 0);
});

test("writes never overlap and intermediate seeks coalesce", async () => {
  const blocker = Promise.withResolvers();
  const calls = [];
  const save = queueWriter(async (snapshot) => {
    calls.push(snapshot.seconds);
    await blocker.promise;
  }, assert.fail);
  const snapshot = { tracks, index: 1, seconds: 1 };
  const first = save(snapshot);
  await Promise.resolve();
  const second = save({ ...snapshot, seconds: 2 });
  const last = save({ ...snapshot, seconds: 3 });
  assert.deepEqual(calls, [1]);
  blocker.resolve();
  await Promise.all([first, second, last]);
  assert.deepEqual(calls, [1, 3]);
  await save({ ...snapshot, seconds: 3 });
  assert.deepEqual(calls, [1, 3]);
  await save({ ...snapshot, seconds: 3, tracks: [...tracks].reverse() });
  assert.deepEqual(calls, [1, 3, 3]);
});

test("failed saves can retry even while paused", async () => {
  let attempts = 0;
  const errors = [];
  const save = queueWriter(
    async () => {
      if (++attempts === 1) throw Error("offline");
    },
    (e) => errors.push(e.message),
  );
  const snapshot = { tracks, index: 0, seconds: 11 };
  await save(snapshot);
  await save(snapshot);
  await save(snapshot);
  assert.equal(attempts, 2);
  assert.deepEqual(errors, ["offline"]);
});
