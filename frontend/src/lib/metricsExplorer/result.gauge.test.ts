import { expect, it } from 'vitest';
import { blankMxQuery, defaultMxModel, withMetric } from './model';
import { rawGaugesOnly } from './result';

const model = (...queries: ReturnType<typeof withMetric>[]) => ({ ...defaultMxModel(), queries });
const gauge = withMetric(blankMxQuery('A'), 'jvm.memory.used', 'gauge');

it('Toplam yalnız türü bildirilmiş ham göstergede gizlenir', () => {
  expect(rawGaugesOnly(model(gauge), ['A'])).toBe(true);
  expect(rawGaugesOnly(model(withMetric(blankMxQuery('A'), 'jvm.memory.used')), ['A'])).toBe(false); // tahmin
  expect(rawGaugesOnly(model({ ...gauge, fn: 'rate' }), ['A'])).toBe(false);
  expect(rawGaugesOnly(model(gauge, withMetric(blankMxQuery('B'), 'x_total', 'counter')), ['A', 'B'])).toBe(false);
  expect(rawGaugesOnly({ ...model(gauge), mode: 'code' }, ['code'])).toBe(false);
});
