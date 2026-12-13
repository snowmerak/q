export interface AdaptiveRmsOptions {
  /** Milliseconds of continuous silence after speech required to trigger auto-stop. */
  silenceMs: number;
  /** Initial window (ms) used to estimate background ambient noise floor. Default 300ms. */
  calibrationMs?: number;
  /** Minimum speech duration (ms) above threshold before auto-stop is armed. Default 180ms. */
  minSpeechMs?: number;
  /** Auto-cancel recording if no speech is detected within this many ms (0 disables). Default 15000ms. */
  noSpeechTimeoutMs?: number;
}

export interface AdaptiveRmsStepResult {
  level: number;
  speechThreshold: number;
  speechDetected: boolean;
  isSpeaking: boolean;
  silenceProgress: number;
  shouldAutoStop: boolean;
  shouldAutoCancel: boolean;
}

export function computeRms(samples: Float32Array): number {
  if (samples.length === 0) return 0;
  let sumSq = 0;
  for (let i = 0; i < samples.length; i++) {
    const s = samples[i] ?? 0;
    sumSq += s * s;
  }
  return Math.sqrt(sumSq / samples.length);
}

/** Maps raw PCM RMS amplitude into a responsive 0..1 UI meter level. */
export function normalizeAudioLevel(rms: number): number {
  if (!Number.isFinite(rms) || rms <= 0.002) return 0;
  // Soft logarithmic curve: 0.01 -> ~0.18, 0.05 -> ~0.52, 0.15+ -> ~0.9-1.0
  const scaled = Math.log10(1 + rms * 45) / Math.log10(1 + 0.25 * 45);
  return Math.max(0, Math.min(1, scaled));
}

export function createAdaptiveRmsTracker(options: AdaptiveRmsOptions) {
  const silenceMs = Math.max(300, Math.min(15000, options.silenceMs));
  const calibrationMs = options.calibrationMs ?? 300;
  const minSpeechMs = options.minSpeechMs ?? 180;
  const noSpeechTimeoutMs = options.noSpeechTimeoutMs ?? 15000;

  let elapsedMs = 0;
  let noiseFloor = 0.005;
  let noiseSamples = 0;
  let activeSpeechMs = 0;
  let speechDetected = false;
  let silentForMs = 0;

  const currentSpeechThreshold = () => Math.max(0.015, Math.min(0.12, noiseFloor * 2.5));

  const step = (rms: number, dtMs: number): AdaptiveRmsStepResult => {
    const dt = Math.max(0, dtMs);
    elapsedMs += dt;

    if (elapsedMs <= calibrationMs && !speechDetected) {
      noiseSamples += 1;
      noiseFloor += (rms - noiseFloor) / noiseSamples;
    }

    const speechThreshold = currentSpeechThreshold();
    const silenceThreshold = speechThreshold * 0.72;
    const isSpeaking = rms >= speechThreshold;

    if (!speechDetected) {
      if (isSpeaking) {
        activeSpeechMs += dt;
        if (activeSpeechMs >= minSpeechMs) {
          speechDetected = true;
          silentForMs = 0;
        }
      } else {
        activeSpeechMs = Math.max(0, activeSpeechMs - dt * 0.5);
        // Adapt noise floor slowly downward in quiet environments prior to speech.
        if (elapsedMs > calibrationMs && rms < speechThreshold * 0.8) {
          noiseFloor = noiseFloor * 0.96 + rms * 0.04;
        }
      }

      const shouldAutoCancel =
        noSpeechTimeoutMs > 0 && !speechDetected && elapsedMs >= noSpeechTimeoutMs;

      return {
        level: normalizeAudioLevel(rms),
        speechThreshold,
        speechDetected,
        isSpeaking,
        silenceProgress: 0,
        shouldAutoStop: false,
        shouldAutoCancel,
      };
    }

    if (rms < silenceThreshold) {
      silentForMs += dt;
    } else if (rms >= speechThreshold) {
      silentForMs = 0;
    }

    const silenceProgress = Math.max(0, Math.min(1, silentForMs / silenceMs));
    return {
      level: normalizeAudioLevel(rms),
      speechThreshold,
      speechDetected: true,
      isSpeaking,
      silenceProgress,
      shouldAutoStop: silentForMs >= silenceMs,
      shouldAutoCancel: false,
    };
  };

  const resetUtterance = () => {
    activeSpeechMs = 0;
    speechDetected = false;
    silentForMs = 0;
  };

  return { step, resetUtterance };
}
