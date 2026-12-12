import type { EffortLevel, ProviderOption } from '../bindings/cardivore/internal/agent/models.js';
import type { ModelConfig } from '../bindings/cardivore/internal/store/models.js';
import {
  resolveOverallDefault,
  resolveProviderDefault,
  resolveProviderDefaultModel,
  resolveProviderSwitch,
} from './modelConfig.ts';

const eq = (actual: unknown, expected: unknown, label: string): void => {
  const a = JSON.stringify(actual);
  const e = JSON.stringify(expected);
  if (a !== e) throw new Error(`${label}: expected ${e}, got ${a}`);
};

const providers: ProviderOption[] = [
  {
    id: 'gemini',
    name: 'Gemini',
    models: [
      { id: 'neon', name: 'Neon', efforts: ['low', 'high'] as EffortLevel[], defaultEffort: 'high' as EffortLevel },
      { id: 'carbon', name: 'Carbon', efforts: ['low', 'medium'] as EffortLevel[], defaultEffort: 'medium' as EffortLevel },
    ],
  },
  {
    id: 'claude',
    name: 'Claude',
    models: [
      { id: 'opus', name: 'Opus', efforts: ['high', 'max'] as EffortLevel[], defaultEffort: 'high' as EffortLevel },
      { id: 'sonnet', name: 'Sonnet', efforts: ['low', 'high'] as EffortLevel[], defaultEffort: 'high' as EffortLevel },
    ],
  },
  {
    id: 'cursor',
    name: 'Cursor',
    models: [
      { id: 'sonnet', name: 'Sonnet', efforts: ['high'] as EffortLevel[], defaultEffort: 'high' as EffortLevel },
      { id: 'auto', name: 'Auto', efforts: [] as EffortLevel[], defaultEffort: '' as EffortLevel },
    ],
  },
];

// Empty config falls back to the first provider and its first model.
eq(
  resolveOverallDefault(providers, null),
  { providerId: 'gemini', modelId: 'neon', effort: 'high' },
  'empty config fallback',
);

// Saved overall default overrides provider, model, and effort.
const saved: ModelConfig = {
  defaultProviderId: 'cursor',
  defaultModelId: 'auto',
  defaultEffort: '',
  providerDefaults: {
    gemini: 'carbon',
    claude: 'sonnet',
    cursor: 'auto',
  },
  providerEfforts: {
    gemini: 'low',
    claude: 'low',
  },
};
eq(
  resolveOverallDefault(providers, saved),
  { providerId: 'cursor', modelId: 'auto', effort: '' },
  'saved overall default',
);
eq(
  resolveProviderDefault(providers[0], saved),
  { providerId: 'gemini', modelId: 'carbon', effort: 'low' },
  'saved provider default with effort',
);

// Switching providers picks the configured provider default and effort.
eq(
  resolveProviderSwitch(providers[1], saved, 'opus', 'high' as EffortLevel),
  { providerId: 'claude', modelId: 'sonnet', effort: 'low' },
  'switch to claude uses provider default and effort',
);
eq(
  resolveProviderSwitch(providers[0], saved, 'neon', 'high' as EffortLevel),
  { providerId: 'gemini', modelId: 'carbon', effort: 'low' },
  'switch to gemini uses provider default and effort',
);

// Missing provider default falls back to matching model ID, then first model.
eq(resolveProviderDefaultModel(providers[2], null, 'auto')?.id, 'auto', 'fallback to matching id');
eq(resolveProviderDefaultModel(providers[2], null, 'nonexistent')?.id, 'sonnet', 'fallback to first model');

console.log('modelConfig tests passed');
