// @vitest-environment jsdom
// MCP bağlantı bilgisi: adres hep görünür, token üretilince komut ve ayar hazır.
import { describe, it, expect, vi } from 'vitest';
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { MemoryRouter } from 'react-router';

vi.mock('@/lib/api', () => ({
  api: { listAPITokens: async () => ({ tokens: [] }), createAPIToken: async () => ({ token: 'cmk_ornek' }) },
}));
vi.mock('@/components/coremetry/Confirm', () => ({ useConfirm: () => async () => true }));
import { ApiTokensTab, mcpJSON } from './ApiTokensTab';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };

describe('API Tokens — MCP bağlantısı', () => {
  it('adres baştan görünür; token üretilince komut hazır', async () => {
    const host = document.body.appendChild(document.createElement('div'));
    const root = createRoot(host);
    await act(async () => root.render(<MemoryRouter><ApiTokensTab /></MemoryRouter>));
    const url = `${window.location.origin}/api/mcp`;
    expect(host.textContent).toContain(url);
    expect(host.textContent).not.toContain('claude mcp add');

    const input = host.querySelector('input') as HTMLInputElement;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set?.call(input, 'odeme-ekibi');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => [...host.querySelectorAll('button')].find(b => b.textContent?.includes('Token üret'))?.click());
    expect(host.textContent).toContain(`claude mcp add --transport http coremetry ${url} --header "Authorization: Bearer cmk_ornek"`);
    expect(JSON.parse(mcpJSON('cmk_ornek')).mcpServers.coremetry).toEqual({ url, headers: { Authorization: 'Bearer cmk_ornek' } });
    await act(async () => root.unmount());
  });
});
