import { expect, it } from 'vitest'
import {
  catalogLabel,
  discoveredModelLabel,
  modelNameWithThinking,
  connectionStatusInfo,
  connectionStatusMeta,
  modelCatalogFor,
  providerLabel,
  providerShortLabel,
  providerControls,
} from '@/lib/aiProviders'
import { AI_MODELS } from '@/generated/aiModels'

it('names every supported provider and falls back to the raw identifier', () => {
  expect(providerLabel('openai_chatgpt')).toBe('ChatGPT subscription')
  expect(providerLabel('openai_compatible')).toBe('Compatible endpoint')
  expect(providerShortLabel('openrouter')).toBe('OpenRouter')
  expect(providerLabel('some_future_provider')).toBe('some_future_provider')
  expect(providerShortLabel('some_future_provider')).toBe('some_future_provider')
})

it('groups suggested models by catalog tier and hides disabled entries', () => {
  const groups = modelCatalogFor('openai').filter(group => group.key !== 'latest')
  expect(groups.length).toBeGreaterThan(0)
  const order = AI_MODELS.tiers.map((tier) => tier.key).filter((key) => groups.some((group) => group.key === key))
  expect(groups.map((group) => group.key)).toEqual(order)
  const suggested = groups.flatMap((group) => group.models.map((model) => model.selectionModel))
  const disabled = AI_MODELS.models.filter((model) => model.provider === 'openai' && !model.enabled)
  for (const model of disabled) expect(suggested).not.toContain(model.selection_model)
})

it('suggests ChatGPT models and leaves compatible endpoints free text', () => {
  expect(modelCatalogFor('openai_chatgpt').flatMap(group => group.models.map(model => model.selectionModel))).toEqual(['gpt-6.3-astra', 'gpt-6.2-sol', 'gpt-6.2-astra', 'gpt-6.1-terra', 'gpt-6-luna'])
  expect(catalogLabel('openai_chatgpt', 'gpt-6.3-astra')).toBe('GPT-6.3 Astra')
  expect(catalogLabel('openai_chatgpt', 'gpt-6.2-sol')).toBe('GPT-6.2 Sol')
  expect(catalogLabel('openai_chatgpt', 'gpt-6.2-astra')).toBe('GPT-6.2 Astra')
  expect(modelCatalogFor('openai_compatible')).toEqual([])
})

it('resolves catalog display names only for known identifiers', () => {
  const known = AI_MODELS.models.find((model) => model.provider === 'openai' && model.enabled)!
  expect(catalogLabel('openai', known.selection_model)).toBe(known.label)
  expect(catalogLabel('openai_compatible', 'my-local-model')).toBeUndefined()
  expect(catalogLabel('openrouter', 'deepseek/deepseek-v4.1-flash-1214:nitro')).toBe('DeepSeek V4.1 Flash 1214 (Nitro)')
  expect(discoveredModelLabel('openai', { id: 'gpt-6.3-astra', name: 'gpt-6.3-astra' })).toBe('GPT-6.3 Astra')
  expect(discoveredModelLabel('openai', { id: 'gpt-6.3-astra', name: 'Astra preview' })).toBe('Astra preview')
})

it('describes every connection status and tolerates unknown ones', () => {
  expect(Object.keys(connectionStatusMeta).sort()).toEqual([
    'connected',
    'disconnected',
    'pending',
    'reauthorization_required',
    'unconfigured',
  ])
  expect(connectionStatusInfo('reauthorization_required')).toEqual({ label: 'Reconnect required', tone: 'attention' })
  expect(connectionStatusInfo('brand_new_status').label).toBe('brand new status')
})

it('exposes model controls only where the provider supports them', () => {
  expect(providerControls('openai').serviceTier).toBe(true)
  expect(providerControls('anthropic').reasoningEffort).toBe(false)
  expect(providerControls('openrouter').openrouterQuantizations).toBe(true)
  expect(providerControls('openai_compatible')).toEqual({
    reasoningEffort: false,
    serviceTier: false,
    openrouterQuantizations: false,
  })
})

it.each([
  ['openai', ['gpt-6.3-astra', 'gpt-6.2-sol']],
  ['anthropic', ['claude-fable-5-2', 'claude-opus-5-5']],
  ['openrouter', ['openai/gpt-6.3-astra', 'openai/gpt-6.2-sol', 'anthropic/claude-fable-5.2', 'anthropic/claude-opus-5.5']],
])('offers newer models for %s without duplicate suggestions', (provider, ids) => {
  const groups = modelCatalogFor(provider)
  expect(groups[0]).toMatchObject({ key: 'latest', label: 'Latest models' })
  expect(groups[0].models.map(model => model.selectionModel)).toEqual(ids)
  const all = groups.flatMap(group => group.models)
  expect(new Set(all.map(model => model.selectionModel)).size).toBe(all.length)
  for (const id of ids) expect(catalogLabel(provider, id)).toBeTruthy()
})

it('appends saved thinking levels without guessing defaults or repeating an existing suffix', () => {
  expect(modelNameWithThinking('GPT 6 Astra', 'low')).toBe('GPT 6 Astra - Low')
  expect(modelNameWithThinking('Review model', 'xhigh')).toBe('Review model - Extra high')
  expect(modelNameWithThinking('GPT 6 Astra')).toBe('GPT 6 Astra')
  expect(modelNameWithThinking('GPT 6 Astra', 'default')).toBe('GPT 6 Astra')
  expect(modelNameWithThinking('GPT 6 Astra - Low', 'low')).toBe('GPT 6 Astra - Low')
})

it('hides legacy catalog models from suggestions but keeps their labels', () => {
  const ids = modelCatalogFor('openai').flatMap(group => group.models.map(model => model.selectionModel))
  expect(ids).not.toContain('gpt-5-mini')
  expect(ids).toContain('gpt-6.1-terra')
  expect(ids).toContain('gpt-6.2-astra')
  expect(catalogLabel('openai', 'gpt-5-mini')).toBe('GPT-5 mini')
})
