import test from "node:test";
import assert from "node:assert/strict";
import { swipeDirection } from "../src/gesture.ts";

test("horizontal cover gestures leave scrolling, diagonal motion and taps alone", () => {
  for (const [x, y, t] of [
    [5, 0, 20],
    [0, -132, 50],
    [100, 91, 150],
    [-45, 2, 500],
  ]) {
    assert.equal(swipeDirection("x", x, y, t), 0);
  }
  assert.equal(swipeDirection("x", -45, 6, 135), -1);
  assert.equal(swipeDirection("x", 92, 4, 820), 1);
});

test("vertical handles accept deliberate pulls only", () => {
  assert.equal(swipeDirection("y", 2, -90, 300), -1);
  assert.equal(swipeDirection("y", 2, 60, 130), 1);
  assert.equal(swipeDirection("y", 72, 45, 150), 0);
});
