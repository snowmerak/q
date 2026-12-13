import { computeRms, normalizeAudioLevel } from "./vad";

export interface SileroVadSession {
  stopAndFlush: () => Promise<Float32Array | null>;
  cancel: () => Promise<void>;
}

export interface SileroVadStartOptions {
  stream: MediaStream;
  silenceMs: number;
  shouldKeepAlive?: () => boolean;
  onLevel?: (level: number) => void;
  onSpeechStart?: () => void;
  onSpeechEnd: (audio16k: Float32Array) => void;
  onMisfire?: () => void;
}

export async function startSileroVadSession(
  opts: SileroVadStartOptions,
): Promise<SileroVadSession> {
  const { MicVAD } = await import("@ricky0123/vad-web");

  let ended = false;
  let cancelled = false;
  let flushResolve: ((audio: Float32Array | null) => void) | null = null;
  let vadRef: Awaited<ReturnType<typeof MicVAD.new>> | null = null;

  const vad = await MicVAD.new({
    model: "v5",
    baseAssetPath: "/vad/",
    onnxWASMBasePath: "/vad/",
    ortConfig: (ort) => {
      ort.env.logLevel = "error";
      // Single-threaded WASM avoids SharedArrayBuffer / COOP+COEP requirements in WebView2 & LAN HTTP.
      ort.env.wasm.numThreads = 1;
      ort.env.wasm.proxy = false;
      ort.env.wasm.wasmPaths = "/vad/";
    },
    positiveSpeechThreshold: 0.45,
    negativeSpeechThreshold: 0.3,
    redemptionMs: Math.max(300, Math.min(15000, opts.silenceMs)),
    preSpeechPadMs: 400,
    minSpeechMs: 180,
    submitUserSpeechOnPause: true,
    startOnLoad: false,
    getStream: async () => opts.stream,
    pauseStream: async () => {},
    resumeStream: async () => opts.stream,
    onFrameProcessed: (_probs, frame) => {
      if (cancelled || ended) return;
      opts.onLevel?.(normalizeAudioLevel(computeRms(frame)));
    },
    onSpeechStart: () => {
      if (cancelled || ended) return;
      opts.onSpeechStart?.();
    },
    onSpeechRealStart: () => {
      if (cancelled || ended) return;
      opts.onSpeechStart?.();
    },
    onVADMisfire: () => {
      if (flushResolve) {
        const resolve = flushResolve;
        flushResolve = null;
        resolve(null);
        return;
      }
      if (!cancelled && !ended) {
        opts.onMisfire?.();
      }
    },
    onSpeechEnd: (audio) => {
      if (cancelled) {
        if (flushResolve) {
          const resolve = flushResolve;
          flushResolve = null;
          resolve(null);
        }
        return;
      }
      if (flushResolve) {
        const resolve = flushResolve;
        flushResolve = null;
        ended = true;
        resolve(audio);
        return;
      }
      if (ended) return;
      if (opts.shouldKeepAlive?.()) {
        opts.onSpeechEnd(audio);
        return;
      }
      ended = true;
      void vadRef?.destroy().catch(() => {});
      opts.onSpeechEnd(audio);
    },
  });

  vadRef = vad;
  try {
    await vad.start();
  } catch (err) {
    await vad.destroy().catch(() => {});
    throw err;
  }

  const stopAndFlush = async (): Promise<Float32Array | null> => {
    if (cancelled || ended) return null;
    ended = true;
    const flushPromise = new Promise<Float32Array | null>((resolve) => {
      flushResolve = resolve;
    });
    try {
      await vad.pause();
      // FrameProcessor.pause fires onSpeechEnd/onVADMisfire synchronously when a segment was active.
      // Resolve immediately on next microtask if neither was emitted (e.g. still silent).
      return await Promise.race([
        flushPromise,
        Promise.resolve().then(() => null),
      ]);
    } finally {
      flushResolve = null;
      await vad.destroy().catch(() => {});
    }
  };

  const cancel = async (): Promise<void> => {
    cancelled = true;
    ended = true;
    if (flushResolve) {
      const resolve = flushResolve;
      flushResolve = null;
      resolve(null);
    }
    await vad.destroy().catch(() => {});
  };

  return { stopAndFlush, cancel };
}
