import { useEffect, useRef, useState } from "react";
import type { QClient } from "@/client/api";
import type { ASRVADMode } from "@/client/types";
import { convertAudioBlobToWavFile, encodeWavPCM16, TARGET_ASR_SAMPLE_RATE } from "@/lib/audio";
import { startSileroVadSession, type SileroVadSession } from "@/lib/sileroVad";
import { computeRms, createAdaptiveRmsTracker } from "@/lib/vad";

export type VoiceRecorderPhase = "idle" | "recording" | "transcribing";

export interface UseVoiceRecorderOptions {
  vadMode?: ASRVADMode;
  silenceMs?: number;
  continuous?: boolean;
  onAutoTranscript?: (transcript: string | null) => void | Promise<void>;
  onNotice?: (message: string) => void;
}

function preferredRecordingMimeType(): string | undefined {
  if (typeof MediaRecorder === "undefined" || typeof MediaRecorder.isTypeSupported !== "function") {
    return undefined;
  }
  for (const mime of [
    "audio/webm;codecs=opus",
    "audio/webm",
    "audio/mp4",
    "audio/ogg;codecs=opus",
  ]) {
    if (MediaRecorder.isTypeSupported(mime)) return mime;
  }
  return undefined;
}

interface SegmentRecorder {
  stop: (discard: boolean) => Promise<Blob | null>;
  abort: () => void;
}

function startSegmentRecorder(stream: MediaStream): SegmentRecorder {
  const mimeType = preferredRecordingMimeType();
  const rec = mimeType
    ? new MediaRecorder(stream, { mimeType })
    : new MediaRecorder(stream);
  const chunks: Blob[] = [];
  let aborted = false;

  rec.ondataavailable = (ev) => {
    if (!aborted && ev.data.size > 0) {
      chunks.push(ev.data);
    }
  };
  rec.start(250);

  const stop = (discard: boolean) =>
    new Promise<Blob | null>((resolve) => {
      if (discard || aborted) {
        aborted = true;
      }
      const finalize = () => {
        if (discard || aborted) {
          chunks.length = 0;
          resolve(null);
          return;
        }
        const resolvedType = rec.mimeType || chunks[0]?.type || "audio/webm";
        const recorded = new Blob(chunks, { type: resolvedType });
        chunks.length = 0;
        resolve(recorded);
      };
      if (rec.state === "inactive") {
        finalize();
        return;
      }
      rec.onstop = finalize;
      try {
        rec.stop();
      } catch {
        finalize();
      }
    });

  const abort = () => {
    aborted = true;
    chunks.length = 0;
    if (rec.state !== "inactive") {
      try {
        rec.stop();
      } catch {
        // Ignore stop errors on abort.
      }
    }
  };

  return { stop, abort };
}

export function useVoiceRecorder(client?: QClient, options?: UseVoiceRecorderOptions) {
  const configuredVadMode: ASRVADMode = options?.vadMode ?? "rms";
  const configuredSilenceMs = options?.silenceMs ?? 1500;
  const configuredContinuous = Boolean(options?.continuous);

  const [phase, setPhase] = useState<VoiceRecorderPhase>("idle");
  const [elapsedSec, setElapsedSec] = useState(0);
  const [error, setError] = useState("");
  const [audioLevel, setAudioLevel] = useState(0);
  const [speechDetected, setSpeechDetected] = useState(false);
  const [silenceProgress, setSilenceProgress] = useState(0);
  const [activeVadMode, setActiveVadMode] = useState<ASRVADMode>(configuredVadMode);
  const [vadLoading, setVadLoading] = useState(false);
  const [transcribingCount, setTranscribingCount] = useState(0);

  const segmentRecorderRef = useRef<SegmentRecorder | null>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const timerRef = useRef<number | null>(null);
  const rmsIntervalRef = useRef<number | null>(null);
  const vadAudioCtxRef = useRef<AudioContext | null>(null);
  const sileroSessionRef = useRef<SileroVadSession | null>(null);
  const sessionIdRef = useRef(0);
  const discardedRef = useRef(false);
  const singleShotTriggeredRef = useRef(false);
  const speechDetectedRef = useRef(false);
  const emittedUtteranceRef = useRef(false);
  const transcribeQueueRef = useRef<Promise<void>>(Promise.resolve());

  const continuousRef = useRef(configuredContinuous);
  const onAutoTranscriptRef = useRef(options?.onAutoTranscript);
  const onNoticeRef = useRef(options?.onNotice);
  const clientRef = useRef(client);

  useEffect(() => {
    continuousRef.current = configuredContinuous;
    onAutoTranscriptRef.current = options?.onAutoTranscript;
    onNoticeRef.current = options?.onNotice;
    clientRef.current = client;
  });

  const canRecordMic =
    typeof navigator !== "undefined" &&
    Boolean(navigator.mediaDevices?.getUserMedia) &&
    typeof MediaRecorder !== "undefined";

  const stopMonitorResources = () => {
    if (timerRef.current !== null) {
      window.clearInterval(timerRef.current);
      timerRef.current = null;
    }
    if (rmsIntervalRef.current !== null) {
      window.clearInterval(rmsIntervalRef.current);
      rmsIntervalRef.current = null;
    }
    const audioCtx = vadAudioCtxRef.current;
    vadAudioCtxRef.current = null;
    if (audioCtx) {
      void audioCtx.close().catch(() => {});
    }
    speechDetectedRef.current = false;
    setAudioLevel(0);
    setSpeechDetected(false);
    setSilenceProgress(0);
    setVadLoading(false);
  };

  const stopStreamTracks = () => {
    if (streamRef.current) {
      for (const track of streamRef.current.getTracks()) {
        track.stop();
      }
      streamRef.current = null;
    }
  };

  const stopResources = () => {
    stopMonitorResources();
    const silero = sileroSessionRef.current;
    sileroSessionRef.current = null;
    if (silero) {
      void silero.cancel().catch(() => {});
    }
    stopStreamTracks();
  };

  const stopResourcesRef = useRef(stopResources);
  useEffect(() => {
    stopResourcesRef.current = stopResources;
  });

  useEffect(() => {
    return () => {
      sessionIdRef.current += 1;
      discardedRef.current = true;
      segmentRecorderRef.current?.abort();
      segmentRecorderRef.current = null;
      stopResourcesRef.current();
    };
  }, []);

  const transcribeAudioFile = async (file: Blob | File): Promise<string | null> => {
    const activeClient = clientRef.current;
    if (!activeClient) {
      setError("API client unavailable.");
      return null;
    }
    setError("");
    setPhase("transcribing");
    try {
      const wavFile = await convertAudioBlobToWavFile(file);
      const res = await activeClient.transcribeAudio(wavFile);
      return res.text.trim();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Audio transcription failed");
      return null;
    } finally {
      setPhase("idle");
      setElapsedSec(0);
    }
  };

  const transcribe16kFloatAudio = async (samples16k: Float32Array): Promise<string | null> => {
    const wavBytes = encodeWavPCM16(samples16k, TARGET_ASR_SAMPLE_RATE);
    const wavFile = new File([wavBytes], "speech.wav", { type: "audio/wav" });
    return transcribeAudioFile(wavFile);
  };

  const enqueueBackgroundTranscription = (
    sessionId: number,
    loadWav: () => Promise<File | null>,
  ): Promise<void> => {
    if (discardedRef.current || sessionId !== sessionIdRef.current) {
      return Promise.resolve();
    }
    setTranscribingCount((c) => c + 1);
    const next = transcribeQueueRef.current
      .then(async () => {
        if (discardedRef.current || sessionId !== sessionIdRef.current) return;
        const activeClient = clientRef.current;
        if (!activeClient) {
          setError("API client unavailable.");
          return;
        }
        try {
          const wavFile = await loadWav();
          if (!wavFile || wavFile.size === 0 || discardedRef.current || sessionId !== sessionIdRef.current) {
            return;
          }
          const res = await activeClient.transcribeAudio(wavFile);
          if (discardedRef.current || sessionId !== sessionIdRef.current) return;
          const text = res.text.trim();
          if (text) {
            await onAutoTranscriptRef.current?.(text);
          }
        } catch (err) {
          if (!discardedRef.current && sessionId === sessionIdRef.current) {
            setError(err instanceof Error ? err.message : "Audio transcription failed");
          }
        }
      })
      .finally(() => {
        if (sessionId === sessionIdRef.current) {
          setTranscribingCount((c) => Math.max(0, c - 1));
        }
      });
    transcribeQueueRef.current = next;
    return next;
  };

  const stopAndTranscribe = async (): Promise<string | null> => {
    const sessionId = sessionIdRef.current;
    const seg = segmentRecorderRef.current;
    const silero = sileroSessionRef.current;
    if (!seg && !silero) {
      stopResources();
      setPhase("idle");
      return null;
    }

    const hadSpeechBeforeStop = speechDetectedRef.current;
    const wasContinuous = continuousRef.current || emittedUtteranceRef.current;

    setError("");
    singleShotTriggeredRef.current = true;
    stopMonitorResources();

    let flushed16k: Float32Array | null = null;
    if (silero) {
      sileroSessionRef.current = null;
      flushed16k = await silero.stopAndFlush();
    }

    if (wasContinuous) {
      if (flushed16k && flushed16k.length > 0 && !discardedRef.current) {
        segmentRecorderRef.current = null;
        await seg?.stop(true);
        stopStreamTracks();
        const finalSamples = flushed16k;
        void enqueueBackgroundTranscription(sessionId, async () => {
          const wavBytes = encodeWavPCM16(finalSamples, TARGET_ASR_SAMPLE_RATE);
          return new File([wavBytes], "speech.wav", { type: "audio/wav" });
        });
      } else if (hadSpeechBeforeStop || !emittedUtteranceRef.current) {
        segmentRecorderRef.current = null;
        const finalBlob = seg ? await seg.stop(false) : null;
        stopStreamTracks();
        if (finalBlob && finalBlob.size > 0 && !discardedRef.current) {
          void enqueueBackgroundTranscription(sessionId, () => convertAudioBlobToWavFile(finalBlob));
        }
      } else {
        segmentRecorderRef.current = null;
        await seg?.stop(true);
        stopStreamTracks();
      }

      setPhase("transcribing");
      await transcribeQueueRef.current;
      if (sessionId === sessionIdRef.current) {
        setPhase("idle");
        setElapsedSec(0);
      }
      return null;
    }

    if (flushed16k && flushed16k.length > 0 && !discardedRef.current) {
      segmentRecorderRef.current = null;
      await seg?.stop(true);
      stopStreamTracks();
      return transcribe16kFloatAudio(flushed16k);
    }

    segmentRecorderRef.current = null;
    const blob = seg ? await seg.stop(false) : null;
    stopStreamTracks();
    if (!blob || blob.size === 0) {
      setPhase("idle");
      setElapsedSec(0);
      return "";
    }
    return transcribeAudioFile(blob);
  };

  const cancelRecording = () => {
    sessionIdRef.current += 1;
    discardedRef.current = true;
    singleShotTriggeredRef.current = true;
    segmentRecorderRef.current?.abort();
    segmentRecorderRef.current = null;
    transcribeQueueRef.current = Promise.resolve();
    stopResources();
    setTranscribingCount(0);
    setPhase("idle");
    setElapsedSec(0);
  };

  const startRmsMonitor = (
    stream: MediaStream,
    silenceMs: number,
    autoStopEnabled: boolean,
    sessionId: number,
  ) => {
    const AudioCtx =
      typeof window !== "undefined"
        ? window.AudioContext ||
          (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext
        : undefined;
    if (!AudioCtx) return;

    try {
      const ctx = new AudioCtx();
      const source = ctx.createMediaStreamSource(stream);
      const analyser = ctx.createAnalyser();
      analyser.fftSize = 1024;
      source.connect(analyser);
      vadAudioCtxRef.current = ctx;

      const sampleBuf = new Float32Array(analyser.fftSize);
      const tracker = createAdaptiveRmsTracker({
        silenceMs,
        noSpeechTimeoutMs: continuousRef.current ? 0 : 15000,
      });
      const tickMs = 60;

      rmsIntervalRef.current = window.setInterval(() => {
        if (discardedRef.current || singleShotTriggeredRef.current || sessionId !== sessionIdRef.current) {
          return;
        }
        analyser.getFloatTimeDomainData(sampleBuf);
        const rms = computeRms(sampleBuf);
        const step = tracker.step(rms, tickMs);
        speechDetectedRef.current = step.speechDetected;
        setAudioLevel(step.level);
        setSpeechDetected(step.speechDetected);
        setSilenceProgress(autoStopEnabled ? step.silenceProgress : 0);

        if (!autoStopEnabled) return;

        if (step.shouldAutoStop) {
          if (continuousRef.current) {
            emittedUtteranceRef.current = true;
            tracker.resetUtterance();
            speechDetectedRef.current = false;
            setSpeechDetected(false);
            setSilenceProgress(0);

            const finishedSeg = segmentRecorderRef.current;
            if (streamRef.current) {
              segmentRecorderRef.current = startSegmentRecorder(streamRef.current);
            } else {
              segmentRecorderRef.current = null;
            }
            if (finishedSeg) {
              const blobPromise = finishedSeg.stop(false);
              void enqueueBackgroundTranscription(sessionId, async () => {
                const blob = await blobPromise;
                if (!blob || blob.size === 0) return null;
                return convertAudioBlobToWavFile(blob);
              });
            }
            return;
          }

          singleShotTriggeredRef.current = true;
          void stopAndTranscribe().then((transcript) => {
            if (!discardedRef.current && sessionId === sessionIdRef.current) {
              void onAutoTranscriptRef.current?.(transcript);
            }
          });
        } else if (step.shouldAutoCancel && !continuousRef.current) {
          cancelRecording();
          onNoticeRef.current?.("No speech detected.");
        }
      }, tickMs);
    } catch {
      // Level meter / RMS VAD unavailable on this browser; manual stop still works.
    }
  };

  const startRecording = async () => {
    if (!canRecordMic) {
      setError("Microphone recording requires HTTPS or localhost. Use audio file upload instead.");
      return false;
    }
    if (phase !== "idle") return false;

    const sessionId = ++sessionIdRef.current;
    setError("");
    discardedRef.current = false;
    singleShotTriggeredRef.current = false;
    speechDetectedRef.current = false;
    emittedUtteranceRef.current = false;
    transcribeQueueRef.current = Promise.resolve();
    setAudioLevel(0);
    setSpeechDetected(false);
    setSilenceProgress(0);
    setTranscribingCount(0);
    setActiveVadMode(configuredVadMode);

    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        audio: {
          channelCount: 1,
          echoCancellation: true,
          noiseSuppression: true,
        },
      });
      if (discardedRef.current || sessionId !== sessionIdRef.current) {
        for (const track of stream.getTracks()) track.stop();
        return false;
      }

      streamRef.current = stream;
      segmentRecorderRef.current = startSegmentRecorder(stream);
      setElapsedSec(0);
      setPhase("recording");

      const startedAt = Date.now();
      timerRef.current = window.setInterval(() => {
        setElapsedSec(Math.floor((Date.now() - startedAt) / 1000));
      }, 500);

      if (configuredVadMode === "rms") {
        startRmsMonitor(stream, configuredSilenceMs, true, sessionId);
      } else if (configuredVadMode === "off") {
        startRmsMonitor(stream, configuredSilenceMs, false, sessionId);
      } else if (configuredVadMode === "silero") {
        setVadLoading(true);
        void startSileroVadSession({
          stream,
          silenceMs: configuredSilenceMs,
          shouldKeepAlive: () => continuousRef.current,
          onLevel: (lvl) => {
            if (!discardedRef.current && !singleShotTriggeredRef.current && sessionId === sessionIdRef.current) {
              setAudioLevel(lvl);
            }
          },
          onSpeechStart: () => {
            if (!discardedRef.current && !singleShotTriggeredRef.current && sessionId === sessionIdRef.current) {
              speechDetectedRef.current = true;
              setSpeechDetected(true);
            }
          },
          onSpeechEnd: (audio16k) => {
            if (discardedRef.current || singleShotTriggeredRef.current || sessionId !== sessionIdRef.current) {
              return;
            }
            if (continuousRef.current) {
              emittedUtteranceRef.current = true;
              speechDetectedRef.current = false;
              setSpeechDetected(false);
              setSilenceProgress(0);

              const prevSeg = segmentRecorderRef.current;
              segmentRecorderRef.current = streamRef.current
                ? startSegmentRecorder(streamRef.current)
                : null;
              void prevSeg?.stop(true);

              const samples = audio16k;
              void enqueueBackgroundTranscription(sessionId, async () => {
                const wavBytes = encodeWavPCM16(samples, TARGET_ASR_SAMPLE_RATE);
                return new File([wavBytes], "speech.wav", { type: "audio/wav" });
              });
              return;
            }

            singleShotTriggeredRef.current = true;
            sileroSessionRef.current = null;
            stopMonitorResources();
            const prevSeg = segmentRecorderRef.current;
            segmentRecorderRef.current = null;
            void prevSeg?.stop(true).then(() => {
              stopStreamTracks();
              void transcribe16kFloatAudio(audio16k).then((transcript) => {
                if (!discardedRef.current && sessionId === sessionIdRef.current) {
                  void onAutoTranscriptRef.current?.(transcript);
                }
              });
            });
          },
          onMisfire: () => {
            if (!discardedRef.current && !singleShotTriggeredRef.current && sessionId === sessionIdRef.current) {
              speechDetectedRef.current = false;
              setSpeechDetected(false);
            }
          },
        })
          .then((session) => {
            setVadLoading(false);
            if (
              discardedRef.current ||
              singleShotTriggeredRef.current ||
              !streamRef.current ||
              sessionId !== sessionIdRef.current
            ) {
              void session.cancel().catch(() => {});
              return;
            }
            sileroSessionRef.current = session;
          })
          .catch(() => {
            setVadLoading(false);
            if (
              discardedRef.current ||
              singleShotTriggeredRef.current ||
              !streamRef.current ||
              sessionId !== sessionIdRef.current
            ) {
              return;
            }
            setActiveVadMode("rms");
            onNoticeRef.current?.("Silero VAD unavailable; using adaptive silence detection.");
            startRmsMonitor(stream, configuredSilenceMs, true, sessionId);
          });
      }
      return true;
    } catch (err) {
      stopResources();
      const msg =
        err instanceof Error
          ? err.message
          : "Could not access microphone. Check browser permissions or upload audio.";
      setError(msg);
      return false;
    }
  };

  const clearError = () => setError("");

  return {
    canRecordMic,
    phase,
    elapsedSec,
    error,
    clearError,
    audioLevel,
    speechDetected,
    silenceProgress,
    activeVadMode,
    vadLoading,
    transcribingCount,
    startRecording,
    cancelRecording,
    stopAndTranscribe,
    transcribeAudioFile,
  };
}
