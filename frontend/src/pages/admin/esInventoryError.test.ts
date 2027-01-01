import { describe, it, expect } from 'vitest';
import { esInventoryErrorText } from './esInventoryError';
import { uiT } from '@/lib/i18n';

// v1.0.49 — ham yetki hatası yerine düz cümle; 401 ile 403 karışmaz.
describe('esInventoryErrorText', () => {
  it.each([
    ['500: apikey lacks the cluster `monitor` privilege required for _cat/indices (status 403)', uiT('ui.m.esInventoryNoMonitor')],
    ['500: Elasticsearch rejected the credential (status 401) — check the API key', uiT('ui.m.esInventoryKeyRejected')],
    ['dial tcp: timeout', uiT('ui.m.couldNotReadTheIndexInventory', { a: 'dial tcp: timeout' })],
  ])('%s', (err, want) => expect(esInventoryErrorText(err)).toBe(want));
});
