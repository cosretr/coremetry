// @vitest-environment jsdom
// Sunucu logu kuyruğunun kaybı toplam kayba girer; kayıp yokken kartı yoktur.
import { it, expect } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import type { SystemStats } from '@/lib/types';
import { DropsPanel } from './panels';

const zero: SystemStats['drops'] = {
  spansQueueFull: 0, logsQueueFull: 0, metricsQueueFull: 0,
  spansWriteFailed: 0, logsWriteFailed: 0, metricsWriteFailed: 0,
  spansPipeline: 0, logsPipeline: 0, metricsPipeline: 0,
};
it('server log losses count; without them the panel is unchanged', () => {
  expect(renderToStaticMarkup(<DropsPanel drops={zero} />)).toContain('no loss');
  expect(renderToStaticMarkup(<DropsPanel drops={{ ...zero, logsQueueFull: 1 }} />)).not.toContain('Server logs');
  const html = renderToStaticMarkup(<DropsPanel drops={{ ...zero, serverLogsQueueFull: 3, serverLogsWriteFailed: 4 }} />);
  expect(html).toContain('Server logs');
  expect(html).toContain('7 dropped');
});
