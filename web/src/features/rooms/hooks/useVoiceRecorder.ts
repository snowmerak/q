import { useCallback, useEffect, useRef, useState } from "react";
import type { QClient } from "@/client/api";
import { convertAudioBlobToWavFile } from "@/lib/audio";

export type VoiceRecorderPhase = "idle" | "recording" | "transcribing";

function preferredRecordingMimeType(): string | undefined {
  if (typeof MediaRecorder === "undefined" || typeof MediaRecorder.isTypeSupported !== "function") {
    return undefined;
  }
  for (const mime of ["audio/webm;codecs=opus", "audio/webm", "audio/mp4", "audio/ogg;codecs=opus"]) {
    if (MediaRecorder.isTypeSupported(mime)) return mime;
  }
  return undefined;
}

export function useVoiceRecorder(client?: QClient) {
  const [phase, setPhase] = useState<VoiceRecorderPhase>("idle");
  const [elapsedSec, setElapsedSec] = useState(0);
  const [error, setError] = useState("");

  const recorderRef = useRef<MediaRecorder | null>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const chunksRef = useRef<Blob[]>([]);
  const timerRef = useRef<number | null>(null);
  const discardedRef = useRef(false);

  const canRecordMic =
    typeof navigator !== "undefined" &&
    Boolean(navigator.mediaDevices?.getUserMedia) &&
    typeof MediaRecorder !== "undefined";

  const stopResources = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearInterval(timerRef.current);
      timerRef.current = null;
    }
    if (streamRef.current) {
      for (const track of streamRef.current.getTracks()) {
        track.stop();
      }
      streamRef.current = null;
    }
  }, []);

  useEffect(() => {
    return () => {
      discardedRef.current = true;
      const rec = recorderRef.current;
      recorderRef.current = null;
      if (rec && rec.state !== "inactive") {
        try {
          rec.stop();
        } catch {
          // Ignore teardown errors when unmounting mid-recording.
        }
      }
      stopResources();
    };
  }, [stopResources]);

  const startRecording = useCallback(async () => {
    if (!canRecordMic) {
      setError("Microphone recording requires HTTPS or localhost. Use audio file upload instead.");
      return false;
    }
    if (phase !== "idle") return false;
    setError("");
    discardedRef.current = false;

    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        audio: {
          channelCount: 1,
          echoCancellation: true,
          noiseSuppression: true,
        },
      });
      const mimeType = preferredRecordingMimeType();
      const recorder = mimeType
        ? new MediaRecorder(stream, { mimeType })
        : new MediaRecorder(stream);

      chunksRef.current = [];
      recorder.ondataavailable = (ev) => {
        if (ev.data.size > 0) {
          chunksRef.current.push(ev.data);
        }
      };

      streamRef.current = stream;
      recorderRef.current = recorder;
      recorder.start(250);
      setElapsedSec(0);
      setPhase("recording");

      const startedAt = Date.now();
      timerRef.current = window.setInterval(() => {
        setElapsedSec(Math.floor((Date.now() - startedAt) / 1000));
      }, 500);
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
  }, [canRecordMic, phase, stopResources]);

  const cancelRecording = useCallback(() => {
    discardedRef.current = true;
    const rec = recorderRef.current;
    recorderRef.current = null;
    chunksRef.current = [];
    if (rec && rec.state !== "inactive") {
      try {
        rec.stop();
      } catch {
        // Ignore stop errors on cancel.
      }
    }
    stopResources();
    setPhase("idle");
    setElapsedSec(0);
  }, [stopResources]);

  const transcribeAudioFile = useCallback(
    async (file: Blob | File): Promise<string | null> => {
      if (!client) {
        setError("API client unavailable.");
        return null;
      }
      setError("");
      setPhase("transcribing");
      try {
        const wavFile = await convertAudioBlobToWavFile(file);
        const res = await client.transcribeAudio(wavFile);
        return res.text.trim();
      } catch (err) {
        setError(err instanceof Error ? err.message : "Audio transcription failed");
        return null;
      } finally {
        setPhase("idle");
        setElapsedSec(0);
      }
    },
    [client],
  );

  const stopAndTranscribe = useCallback(async (): Promise<string | null> => {
    const rec = recorderRef.current;
    if (!rec) {
      stopResources();
      setPhase("idle");
      return null;
    }

    setError("");
    const blob = await new Promise<Blob | null>((resolve) => {
      const finalize = () => {
        stopResources();
        recorderRef.current = null;
        if (discardedRef.current) {
          chunksRef.current = [];
          resolve(null);
          return;
        }
        const mimeType = rec.mimeType || chunksRef.current[0]?.type || "audio/webm";
        const recorded = new Blob(chunksRef.current, { type: mimeType });
        chunksRef.current = [];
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

    if (!blob || blob.size === 0) {
      setPhase("idle");
      return "";
    }
    return transcribeAudioFile(blob);
  }, [stopResources, transcribeAudioFile]);

  const clearError = useCallback(() => setError(""), []);

  return {
    canRecordMic,
    phase,
    elapsedSec,
    error,
    clearError,
    startRecording,
    cancelRecording,
    stopAndTranscribe,
    transcribeAudioFile,
  };
}
