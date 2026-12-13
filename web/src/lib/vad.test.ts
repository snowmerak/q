import { describe, expect, it } from "vitest";
import { computeRms, createAdaptiveRmsTracker, normalizeAudioLevel } from "./vad";

describe("adaptive RMS VAD", () => {
  it("computes RMS amplitude and normalized UI levels", () => {
    expect(computeRms(new Float32Array(0))).toBe(0);
    expect(computeRms(new Float32Array([0, 0, 0, 0]))).toBe(0);
    expect(computeRms(new Float32Array([0.5, -0.5, 0.5, -0.5]))).toBeCloseTo(0.5, 5);

    expect(normalizeAudioLevel(0.001)).toBe(0);
    expect(normalizeAudioLevel(0.05)).toBeGreaterThan(0.3);
    expect(normalizeAudioLevel(0.5)).toBe(1);
  });

  it("ignores brief clicks, detects speech, and fires shouldAutoStop after silenceMs", () => {
    const tracker = createAdaptiveRmsTracker({
      silenceMs: 1000,
      calibrationMs: 200,
      minSpeechMs: 180,
    });

    // Ambient noise calibration (200ms @ 0.004)
    for (let i = 0; i < 4; i++) {
      const res = tracker.step(0.004, 50);
      expect(res.speechDetected).toBe(false);
      expect(res.shouldAutoStop).toBe(false);
    }

    // Brief click (50ms) should not arm auto-stop
    const click = tracker.step(0.08, 50);
    expect(click.speechDetected).toBe(false);

    // Silence lets activeSpeechMs decay back below threshold
    for (let i = 0; i < 4; i++) {
      expect(tracker.step(0.003, 50).speechDetected).toBe(false);
    }

    // Sustained speech for 200ms arms speechDetected
    for (let i = 0; i < 4; i++) {
      tracker.step(0.07, 50);
    }
    const midSpeech = tracker.step(0.06, 50);
    expect(midSpeech.speechDetected).toBe(true);
    expect(midSpeech.silenceProgress).toBe(0);

    // Brief pause (500ms) followed by more speech resets silence countdown
    for (let i = 0; i < 10; i++) {
      const pause = tracker.step(0.003, 50);
      expect(pause.shouldAutoStop).toBe(false);
      expect(pause.silenceProgress).toBeCloseTo((i + 1) * 0.05, 2);
    }
    const resumed = tracker.step(0.08, 50);
    expect(resumed.silenceProgress).toBe(0);
    expect(resumed.shouldAutoStop).toBe(false);

    // Full 1000ms continuous silence triggers shouldAutoStop
    let stopped = false;
    for (let i = 0; i < 20; i++) {
      const step = tracker.step(0.003, 50);
      if (step.shouldAutoStop) stopped = true;
    }
    expect(stopped).toBe(true);
  });

  it("auto-cancels when no speech occurs before noSpeechTimeoutMs", () => {
    const tracker = createAdaptiveRmsTracker({
      silenceMs: 1000,
      noSpeechTimeoutMs: 500,
    });

    for (let i = 0; i < 9; i++) {
      expect(tracker.step(0.003, 50).shouldAutoCancel).toBe(false);
    }
    expect(tracker.step(0.003, 50).shouldAutoCancel).toBe(true);
  });

  it("supports continuous multi-utterance dictation via resetUtterance()", () => {
    const tracker = createAdaptiveRmsTracker({
      silenceMs: 600,
      calibrationMs: 100,
      minSpeechMs: 120,
      noSpeechTimeoutMs: 0,
    });

    // Calibration + Utterance 1
    tracker.step(0.004, 100);
    for (let i = 0; i < 3; i++) tracker.step(0.08, 50);
    for (let i = 0; i < 11; i++) {
      expect(tracker.step(0.003, 50).shouldAutoStop).toBe(false);
    }
    expect(tracker.step(0.003, 50).shouldAutoStop).toBe(true);

    // Cut utterance 1 -> reset for utterance 2
    tracker.resetUtterance();
    const afterReset = tracker.step(0.003, 50);
    expect(afterReset.speechDetected).toBe(false);
    expect(afterReset.silenceProgress).toBe(0);
    expect(afterReset.shouldAutoStop).toBe(false);
    expect(afterReset.shouldAutoCancel).toBe(false);

    // Utterance 2 immediately triggers after speech + silence
    for (let i = 0; i < 3; i++) tracker.step(0.08, 50);
    for (let i = 0; i < 11; i++) {
      expect(tracker.step(0.003, 50).shouldAutoStop).toBe(false);
    }
    expect(tracker.step(0.003, 50).shouldAutoStop).toBe(true);
  });
});
