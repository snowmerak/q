import { describe, expect, it } from "vitest";
import { downsampleToSampleRate, encodeWavPCM16, mixDownToMono } from "./audio";

describe("audio WAV encoding helpers", () => {
  it("mixes stereo channels down to mono", () => {
    const left = new Float32Array([1, -0.5, 0.25]);
    const right = new Float32Array([-1, 0.5, 0.75]);
    const mono = mixDownToMono([left, right]);
    expect(Array.from(mono)).toEqual([0, 0, 0.5]);
  });

  it("downsamples 48kHz audio to 16kHz", () => {
    const input = new Float32Array(480);
    for (let i = 0; i < input.length; i++) input[i] = Math.sin(i * 0.1);
    const out = downsampleToSampleRate(input, 48000, 16000);
    expect(out.length).toBe(160);
  });

  it("encodes a valid 16kHz mono PCM16 RIFF/WAVE header and data", () => {
    const samples = new Float32Array([0, 0.5, -0.5, 1, -1]);
    const wav = encodeWavPCM16(samples, 16000);
    expect(wav.byteLength).toBe(44 + samples.length * 2);

    const view = new DataView(wav.buffer);
    const ascii = (offset: number, len: number) =>
      String.fromCharCode(...wav.slice(offset, offset + len));

    expect(ascii(0, 4)).toBe("RIFF");
    expect(view.getUint32(4, true)).toBe(36 + samples.length * 2);
    expect(ascii(8, 4)).toBe("WAVE");
    expect(ascii(12, 4)).toBe("fmt ");
    expect(view.getUint16(20, true)).toBe(1);
    expect(view.getUint16(22, true)).toBe(1);
    expect(view.getUint32(24, true)).toBe(16000);
    expect(view.getUint16(34, true)).toBe(16);
    expect(ascii(36, 4)).toBe("data");
    expect(view.getUint32(40, true)).toBe(samples.length * 2);
  });
});
