import type {
  EffortLevel,
  ModelOption,
  ProviderOption,
} from '../bindings/cardivore/internal/agent/models.js';
import type { ModelConfig } from '../bindings/cardivore/internal/store/models.js';

export interface ModelSelection {
  providerId: string;
  modelId: string;
  effort: EffortLevel;
}

const resolveEffort = (model: ModelOption, ...candidates: (string | undefined)[]): EffortLevel => {
  const efforts = model.efforts ?? [];
  if (efforts.length === 0) return '' as EffortLevel;
  for (const candidate of candidates) {
    if (candidate && efforts.includes(candidate as EffortLevel)) {
      return candidate as EffortLevel;
    }
  }
  return model.defaultEffort;
};

/** Resolve the configured default model for a single provider, falling back to fallbackModelId or its first model. */
export const resolveProviderDefaultModel = (
  provider: ProviderOption,
  config?: ModelConfig | null,
  fallbackModelId?: string,
): ModelOption | null => {
  const models = provider.models ?? [];
  if (models.length === 0) return null;
  const preferredId = config?.providerDefaults?.[provider.id];
  return (
    (preferredId ? models.find((m) => m.id === preferredId) : undefined) ??
    (fallbackModelId ? models.find((m) => m.id === fallbackModelId) : undefined) ??
    models[0]
  );
};

/** Resolve the configured default model and effort for a single provider. */
export const resolveProviderDefault = (
  provider: ProviderOption,
  config?: ModelConfig | null,
): ModelSelection | null => {
  const model = resolveProviderDefaultModel(provider, config);
  if (!model) return null;
  return {
    providerId: provider.id,
    modelId: model.id,
    effort: resolveEffort(model, config?.providerEfforts?.[provider.id]),
  };
};

/** Resolve the overall default provider, model, and effort from saved config + available providers. */
export const resolveOverallDefault = (
  providers: ProviderOption[],
  config?: ModelConfig | null,
): ModelSelection | null => {
  if (providers.length === 0) return null;
  const provider =
    (config?.defaultProviderId ? providers.find((p) => p.id === config.defaultProviderId) : undefined) ??
    providers[0];
  const models = provider.models ?? [];
  if (models.length === 0) return null;

  const model =
    (config?.defaultModelId ? models.find((m) => m.id === config.defaultModelId) : undefined) ??
    resolveProviderDefaultModel(provider, config) ??
    models[0];

  return {
    providerId: provider.id,
    modelId: model.id,
    effort: resolveEffort(model, config?.defaultEffort, config?.providerEfforts?.[provider.id]),
  };
};

/** Resolve the model and effort when switching to another provider in AgentSelector. */
export const resolveProviderSwitch = (
  provider: ProviderOption,
  config: ModelConfig | null | undefined,
  currentModelId: string,
  currentEffort: EffortLevel,
): ModelSelection | null => {
  const model = resolveProviderDefaultModel(provider, config, currentModelId);
  if (!model) return null;
  return {
    providerId: provider.id,
    modelId: model.id,
    effort: resolveEffort(model, config?.providerEfforts?.[provider.id], currentEffort),
  };
};
