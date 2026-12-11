import type { ModelInfo } from "@/client/types";

const COMMON_EFFORTS = ["minimal", "low", "medium", "high", "xhigh", "max", "ultra"];

export function findDiscoveredModel(modelId: string, models: ModelInfo[]): ModelInfo | undefined {
  const clean = modelId.trim();
  if (!clean) return undefined;
  return models.find((m) => m.id === clean);
}

/**
 * Returns supported reasoning_effort options strictly from the selected model's
 * advertised `capabilities.reasoning` metadata (mirroring Q v1's reasoning.ts).
 */
export function reasoningOptions(modelId: string, current: string, models: ModelInfo[]): string[] {
  const discovered = findDiscoveredModel(modelId, models);
  const rc = discovered?.capabilities?.reasoning;
  let values: string[] = [];
  if (rc?.supported && rc.control === "effort") {
    values =
      rc.supported_efforts && rc.supported_efforts.length > 0
        ? [...rc.supported_efforts]
        : [...COMMON_EFFORTS];
  }
  const cleanCurrent = current.trim();
  if (cleanCurrent && !values.includes(cleanCurrent)) {
    values.push(cleanCurrent);
  }
  return [...new Set(values)];
}

/**
 * Keeps `currentEffort` when switching models only if it remains valid for `nextModelId`;
 * otherwise clears it back to `""` (provider / inherited default).
 */
export function reconcileReasoningEffort(
  nextModelId: string,
  currentEffort: string,
  models: ModelInfo[],
): string {
  const clean = currentEffort.trim();
  if (!clean) return "";
  const supported = reasoningOptions(nextModelId, "", models);
  return supported.includes(clean) ? clean : "";
}

export function reasoningCapabilitySummary(modelId: string, models: ModelInfo[]): string | null {
  const discovered = findDiscoveredModel(modelId, models);
  if (!discovered) {
    return modelId.trim() ? "Model metadata not discovered yet" : null;
  }
  const rc = discovered.capabilities?.reasoning;
  if (!rc?.supported) {
    return "Model does not advertise reasoning effort control";
  }
  if (rc.control && rc.control !== "effort") {
    return `Model uses ${rc.control} reasoning control`;
  }
  if (rc.default_effort) {
    return `Default effort: ${rc.default_effort}`;
  }
  return null;
}
