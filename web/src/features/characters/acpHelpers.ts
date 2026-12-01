import type { ModelInfo, ProviderSummary } from "@/client/types";
import { findDiscoveredModel } from "@/components/ui/reasoning-select";

export function providerPrefixOfModel(modelId: string): string {
  const separator = modelId.indexOf("/");
  return separator === -1 ? "" : modelId.slice(0, separator);
}

export function filterModelsByProvider(models: ModelInfo[], providerPrefix: string): ModelInfo[] {
  return providerPrefix
    ? models.filter((model) => model.id.startsWith(`${providerPrefix}/`))
    : models;
}

export function findProviderForModel(
  modelId: string,
  providers: ProviderSummary[],
): ProviderSummary | undefined {
  const prefix = providerPrefixOfModel(modelId);
  return prefix ? providers.find((provider) => provider.prefix === prefix) : undefined;
}

export function isACPModel(
  modelId: string,
  models: ModelInfo[],
  providers: ProviderSummary[],
): boolean {
  return Boolean(
    findDiscoveredModel(modelId, models)?.capabilities?.acp ||
      findProviderForModel(modelId, providers)?.type === "acp",
  );
}

export function acpModeOptions(modelId: string, currentMode: string, models: ModelInfo[]): string[] {
  const discoveredModes =
    findDiscoveredModel(modelId, models)?.capabilities?.acp?.available_modes ?? [];
  return [...new Set([...discoveredModes, currentMode].filter(Boolean))];
}

export function chatModelForProvider(
  models: ModelInfo[],
  providerPrefix: string,
  currentModel: string,
): string {
  if (!providerPrefix || providerPrefixOfModel(currentModel) === providerPrefix) return currentModel;
  return filterModelsByProvider(models, providerPrefix)[0]?.id ?? "";
}
