export const TARGET_ASR_SAMPLE_RATE = 16000;

export function mixDownToMono(channels: readonly Float32Array[]): Float32Array {
  if (channels.length === 0) return new Float32Array(0);
  if (channels.length === 1) return channels[0];
  const length = channels[0].length;
  const out = new Float32Array(length);
  const count = channels.length;
  for (let i = 0; i < length; i++) {
    let sum = 0;
    for (let ch = 0; ch < count; ch++) {
      sum += channels[ch][i] ?? 0;
    }
    out[i] = sum / count;
  }
  return out;
}

export function downsampleToSampleRate(
  samples: Float32Array,
  inputSampleRate: number,
  targetSampleRate = TARGET_ASR_SAMPLE_RATE,
): Float32Array {
  if (
    samples.length === 0 ||
    inputSampleRate <= 0 ||
    targetSampleRate <= 0 ||
    inputSampleRate === targetSampleRate
  ) {
    return samples;
  }
  const ratio = inputSampleRate / targetSampleRate;
  const targetLength = Math.max(1, Math.round(samples.length / ratio));
  const out = new Float32Array(targetLength);
  for (let i = 0; i < targetLength; i++) {
    const pos = i * ratio;
    const left = Math.min(samples.length - 1, Math.floor(pos));
    const right = Math.min(samples.length - 1, left + 1);
    const frac = pos - left;
    out[i] = samples[left] + (samples[right] - samples[left]) * frac;
  }
  return out;
}

export function encodeWavPCM16(
  samples: Float32Array,
  sampleRate = TARGET_ASR_SAMPLE_RATE,
): Uint8Array<ArrayBuffer> {
  const byteLength = 44 + samples.length * 2;
  const buffer = new ArrayBuffer(byteLength);
  const view = new DataView(buffer);

  writeASCII(view, 0, "RIFF");
  view.setUint32(4, 36 + samples.length * 2, true);
  writeASCII(view, 8, "WAVE");
  writeASCII(view, 12, "fmt ");
  view.setUint32(16, 16, true); // PCM fmt chunk size
  view.setUint16(20, 1, true); // PCM format
  view.setUint16(22, 1, true); // Mono
  view.setUint32(24, sampleRate, true);
  view.setUint32(28, sampleRate * 2, true); // Byte rate = sampleRate * channels * bytesPerSample
  view.setUint16(32, 2, true); // Block align
  view.setUint16(34, 16, true); // Bits per sample
  writeASCII(view, 36, "data");
  view.setUint32(40, samples.length * 2, true);

  let offset = 44;
  for (let i = 0; i < samples.length; i++) {
    const clamped = Math.max(-1, Math.min(1, samples[i] ?? 0));
    view.setInt16(offset, clamped < 0 ? clamped * 0x8000 : clamped * 0x7fff, true);
    offset += 2;
  }

  return new Uint8Array(buffer);
}

function writeASCII(view: DataView, offset: number, text: string) {
  for (let i = 0; i < text.length; i++) {
    view.setUint8(offset + i, text.charCodeAt(i));
  }
}

export async function convertAudioBlobToWavFile(
  blob: Blob,
  filename = "speech.wav",
): Promise<File> {
  if (blob.type === "audio/wav" || blob.type === "audio/wave" || blob.type === "audio/x-wav") {
    return blob instanceof File ? blob : new File([blob], filename, { type: "audio/wav" });
  }

  const AudioCtx =
    typeof window !== "undefined"
      ? window.AudioContext ||
        (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext
      : undefined;

  if (!AudioCtx) {
    return blob instanceof File
      ? blob
      : new File([blob], fallbackAudioFilename(blob.type), {
          type: blob.type || "application/octet-stream",
        });
  }

  const ctx = new AudioCtx();
  try {
    const raw = await blob.arrayBuffer();
    const decoded = await ctx.decodeAudioData(raw);
    const channels: Float32Array[] = [];
    for (let ch = 0; ch < decoded.numberOfChannels; ch++) {
      channels.push(decoded.getChannelData(ch));
    }
    const mono = mixDownToMono(channels);
    const resampled = downsampleToSampleRate(mono, decoded.sampleRate, TARGET_ASR_SAMPLE_RATE);
    const wavBytes = encodeWavPCM16(resampled, TARGET_ASR_SAMPLE_RATE);
    return new File([wavBytes], filename, { type: "audio/wav" });
  } catch {
    return blob instanceof File
      ? blob
      : new File([blob], fallbackAudioFilename(blob.type), {
          type: blob.type || "application/octet-stream",
        });
  } finally {
    await ctx.close().catch(() => {});
  }
}

function fallbackAudioFilename(mimeType: string): string {
  const lower = mimeType.toLowerCase();
  if (lower.includes("webm")) return "speech.webm";
  if (lower.includes("ogg")) return "speech.ogg";
  if (lower.includes("mp4") || lower.includes("m4a")) return "speech.m4a";
  if (lower.includes("mpeg") || lower.includes("mp3")) return "speech.mp3";
  return "speech.wav";
}
