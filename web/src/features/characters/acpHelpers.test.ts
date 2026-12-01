import { describe, expect, it } from "vitest";
import type { ModelInfo, ProviderSummary } from "@/client/types";
import { reasoningOptions, reconcileReasoningEffort } from "@/components/ui/reasoning-select";
import {
  acpModeOptions,
  chatModelForProvider,
  filterModelsByProvider,
  findProviderForModel,
  isACPModel,
  providerPrefixOfModel,
} from "./acpHelpers";

const providers: ProviderSummary[] = [
  { id: "antigravity", prefix: "agy", enabled: true, type: "acp" },
  { id: "codex-acp", prefix: "codex-acp", enabled: true, type: "acp" },
  { id: "grok-acp", prefix: "grok-acp", enabled: true, type: "acp" },
  { id: "grok", prefix: "grok", enabled: true, type: "grok" },
];

const models: ModelInfo[] = [
  {
    id: "agy/gemini",
    capabilities: {
      acp: { available_modes: ["default", "plan", "plan"], default_mode: "default" },
      reasoning: { supported: true, control: "effort", supported_efforts: ["low", "high"] },
    },
  },
  { id: "agy/other-model" },
  {
    id: "codex-acp/gpt",
    capabilities: {
      acp: { available_modes: ["default", "plan"] },
      reasoning: { supported: true, control: "effort", supported_efforts: ["medium", "high", "xhigh"] },
    },
  },
  {
    id: "grok-acp/grok",
    capabilities: {
      acp: {},
      reasoning: { supported: true, control: "effort", supported_efforts: ["low", "medium"] },
    },
  },
  { id: "grok/grok" },
];

describe("ACP model selection", () => {
  it("reads the prefix before the first slash", () => {
    expect(providerPrefixOfModel("agy/vendor/gemini")).toBe("agy");
    expect(providerPrefixOfModel("model")).toBe("");
    expect(providerPrefixOfModel("")).toBe("");
  });

  it("filters by the exact prefix and shows all models for the empty prefix", () => {
    expect(filterModelsByProvider(models, "grok").map((model) => model.id)).toEqual(["grok/grok"]);
    expect(filterModelsByProvider(models, "missing")).toEqual([]);
    expect(filterModelsByProvider(models, "")).toEqual(models);
  });

  it("looks up providers by prefix for discovered and custom models", () => {
    expect(findProviderForModel("agy/custom-model", providers)).toBe(providers[0]);
    expect(findProviderForModel("antigravity/gemini", providers)).toBeUndefined();
    expect(findProviderForModel("agy", providers)).toBeUndefined();
  });

  it("recognizes ACP from capabilities or the configured provider", () => {
    expect(isACPModel("agy/gemini", models, [])).toBe(true);
    expect(isACPModel("grok-acp/grok", models, [])).toBe(true);
    expect(isACPModel("agy/other-model", models, providers)).toBe(true);
    expect(isACPModel("codex-acp/custom-model", models, providers)).toBe(true);
    expect(isACPModel("grok/grok", models, providers)).toBe(false);
    expect(isACPModel("", models, providers)).toBe(false);
  });

  it("deduplicates modes and preserves the current override when absent from discovery", () => {
    expect(acpModeOptions("agy/gemini", "plan", models)).toEqual(["default", "plan"]);
    expect(acpModeOptions("agy/gemini", "custom", models)).toEqual(["default", "plan", "custom"]);
    expect(acpModeOptions("grok-acp/grok", "", models)).toEqual([]);
    expect(acpModeOptions("agy/undiscovered", "auto", models)).toEqual(["auto"]);
  });

  it("selects the first discovered model when changing providers and keeps matching overrides", () => {
    expect(chatModelForProvider(models, "agy", "grok/grok")).toBe("agy/gemini");
    expect(chatModelForProvider(models, "agy", "agy/other-model")).toBe("agy/other-model");
    expect(chatModelForProvider(models, "agy", "agy/custom-model")).toBe("agy/custom-model");
    expect(chatModelForProvider(models, "", "agy/gemini")).toBe("agy/gemini");
    expect(chatModelForProvider(models, "missing", "agy/gemini")).toBe("");
  });

  it("uses the selected ACP model's reasoning efforts after each provider change", () => {
    const agy = chatModelForProvider(models, "agy", "");
    expect(reasoningOptions(agy, "", models)).toEqual(["low", "high"]);

    const codex = chatModelForProvider(models, "codex-acp", agy);
    expect(reasoningOptions(codex, "", models)).toEqual(["medium", "high", "xhigh"]);
    expect(reconcileReasoningEffort(codex, "high", models)).toBe("high");
    expect(reconcileReasoningEffort(codex, "low", models)).toBe("");

    const grok = chatModelForProvider(models, "grok-acp", codex);
    expect(reasoningOptions(grok, "", models)).toEqual(["low", "medium"]);
    expect(reconcileReasoningEffort(grok, "high", models)).toBe("");
    expect(reconcileReasoningEffort(grok, "medium", models)).toBe("medium");
  });
});
