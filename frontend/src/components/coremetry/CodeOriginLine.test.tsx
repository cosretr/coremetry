// @vitest-environment jsdom
// Kod yeri satırı: hangi etiket, ne zaman istek, hangi cümle (TR + EN).
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider, keepPreviousData } from '@tanstack/react-query';
import type { CodeLinkResult, SpanRow } from '@/lib/types';
import { setUserLang } from '@/lib/i18n';

const api = vi.hoisted(() => ({ codeLinkStatus: vi.fn(), codeLink: vi.fn(), stackOrigin: vi.fn() }));
vi.mock('@/lib/api', () => ({ api }));
import { CodeOriginLine } from './CodeOriginLine';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
const ATTRS = { 'code.function.name': 'com.example.OrderService.place', 'code.file.path': 'OrderService.java', 'code.line.number': '130' };
const span = (p: Partial<SpanRow>) => ({ traceId: 't1', spanId: 's1', serviceName: 'orders', attributes: {}, resourceAttributes: {}, events: [], ...p }) as SpanRow;
const failed = (stack: string, spanId = 's1') => span({ spanId, events: [{ name: 'exception', timeNano: 1, attributes: { 'exception.stacktrace': stack } }] as SpanRow['events'] });
const result = (p: Partial<CodeLinkResult>): CodeLinkResult => ({ outcome: 'ok', url: '', path: '', repo: 'orders', branch: 'release', version: '', commit: '', reason: '', uncertain: false, capped: false, code: null, noCode: '', ...p });

let host: HTMLDivElement; let root: Root; let qc: QueryClient;
const settle = async () => { for (let i = 0; i < 3; i++) await act(async () => { await new Promise(r => setTimeout(r, 5)); }); };
async function show(s: SpanRow, linksOn = true) {
  act(() => root.render(<QueryClientProvider client={qc}><CodeOriginLine key={s.spanId} span={s} linksOn={linksOn} /></QueryClientProvider>));
  await settle();
}
const click = async () => { act(() => host.querySelector('button')!.click()); await settle(); };

beforeEach(() => {
  api.codeLinkStatus.mockResolvedValue({ configured: true });
  vi.stubGlobal('open', vi.fn());
  qc = new QueryClient({ defaultOptions: { queries: { placeholderData: keepPreviousData } } });
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => setUserLang('tr'));
});
afterEach(() => { act(() => { root.unmount(); setUserLang(null); }); host.remove(); qc.clear(); vi.resetAllMocks(); vi.unstubAllGlobals(); });

describe('CodeOriginLine', () => {
  it('öznitelikten: Kod yeri; tıklanmadan DevOps isteği yok', async () => {
    await show(span({ attributes: ATTRS }));
    expect(host.textContent).toContain('Kod yeri: OrderService.place() · OrderService.java:130');
    expect(host.querySelector('button')!.textContent).toBe('Kodu aç');
    expect(api.codeLink).not.toHaveBeenCalled();
    expect(api.stackOrigin).not.toHaveBeenCalled();
  });

  it('stack izinden: Hatanın çıktığı yer; başka span önceki çerçeveyi göstermez', async () => {
    api.stackOrigin.mockResolvedValueOnce({ frame: { class: 'com.example.A', method: 'b', file: 'A.java', line: 3, likely: false } })
      .mockReturnValueOnce(new Promise(() => {}));
    await show(failed('stack-1'));
    expect(host.textContent).toContain('Hatanın çıktığı yer: A.b() · A.java:3');
    expect(host.textContent).not.toContain('Kod yeri');
    await show(failed('stack-2', 's2'));
    expect(host.textContent).toBe('');
  });

  it('kitaplık sınıfı taşıyan öznitelik yerine stack izi; önek tutmadıysa olası', async () => {
    api.stackOrigin.mockResolvedValue({ frame: { class: 'com.example.A', method: 'b', file: 'A.java', line: 3, likely: true } });
    await show({ ...failed('stack-1'), attributes: { 'code.namespace': 'com.ibm.mq.MQQueue', 'code.function': 'put' } });
    expect(host.textContent).toContain('Hatanın olası çıktığı yer: A.b() · A.java:3');
  });

  it('kaynak yoksa ya da yalnız kitaplık çerçevesi varsa hiç çizilmez', async () => {
    await show(span({}));
    expect(host.innerHTML).toBe('');
    expect(api.codeLinkStatus).not.toHaveBeenCalled();
    api.stackOrigin.mockResolvedValue({ frame: null });
    await show(failed('lib', 's2'));
    expect(host.innerHTML).toBe('');
  });

  it('bağlantı yok: satır var, düğme yok', async () => {
    api.codeLinkStatus.mockResolvedValue({ configured: false });
    await show(span({ attributes: ATTRS }));
    expect(host.textContent).toContain('Kod yeri');
    expect(host.querySelector('button')).toBeNull();
  });

  it('paylaşım sayfası: satır var, hiçbir istek yok', async () => {
    await show(span({ attributes: ATTRS }), false);
    expect(host.textContent).toContain('Kod yeri');
    await show(failed('x', 's2'), false);
    expect(host.innerHTML).toBe('');
    for (const f of Object.values(api)) expect(f).not.toHaveBeenCalled();
  });

  it('Kodu aç: yalnız kimlik gönderir, açar, bağlantı düğmede kalır', async () => {
    api.codeLink.mockResolvedValue(result({ url: 'https://scm.example.invalid/x', version: '1.4.2', commit: 'c0ffee0012345678' }));
    await show(span({ attributes: ATTRS, resourceAttributes: { 'container.image.tag': '1.4.2' } }));
    await click();
    expect(api.codeLink.mock.calls[0][0]).toEqual({ traceId: 't1', spanId: 's1' });
    expect(window.open).toHaveBeenCalledWith('https://scm.example.invalid/x', '_blank', 'noopener,noreferrer');
    expect(host.querySelector('a')!.getAttribute('href')).toBe('https://scm.example.invalid/x');
    expect(host.textContent).toContain('Sürüm 1.4.2, commit c0ffee00.');
  });

  it.each([
    [result({ url: 'https://scm.example.invalid/x' }), 'Çalışan sürüm bilinmiyor. Bağlantı release dalının son hâline gider.', 'The running version is unknown. The link opens the latest state of the release branch.'],
    [result({ url: 'https://scm.example.invalid/x', version: '9.9' }), 'Sürüm 9.9 bir commit ile eşleşmedi.', 'Version 9.9 did not match a commit.'],
    [result({ outcome: 'tree-miss' }), 'Dosya orders deposunda bulunamadı.', 'The file was not found in the orders repository.'],
    [result({ outcome: 'tree-miss', capped: true }), 'orders deposu çok büyük, dosyaların tamamına bakılamadı.', 'The orders repository is too large to check every file.'],
    [result({ url: 'https://scm.example.invalid/x', uncertain: true }), 'Dosyanın tam yolu doğrulanamadı, başka bir dosya olabilir.', 'The full path of the file could not be confirmed, so it may be a different file.'],
    [result({ outcome: 'repo-not-found' }), 'Bu servisin deposu bulunamadı.', 'No repository was found for this service.'],
    [result({ url: 'https://scm.example.invalid/x', noCode: 'version' }), 'Satırlar bu sürüm için doğrulanamadı', 'The lines could not be confirmed for this version'],
    [result({ url: 'https://scm.example.invalid/x', noCode: 'path' }), 'Dosya kesin olarak doğrulanamadı', 'The file could not be confirmed for certain'],
    [result({ url: 'https://scm.example.invalid/x', noCode: 'line' }), 'Satır numarası doğrulanamadı', 'The line number could not be confirmed'],
    [result({ url: 'https://scm.example.invalid/x', noCode: 'denied' }), 'kaynak kod sayılmadığı için', 'does not count as source code'],
    [result({ url: 'https://scm.example.invalid/x', noCode: 'read' }), 'Dosya okunamadı', 'The file could not be read'],
    [result({ outcome: 'span-not-found' }), "Bu span'in kaydı bulunamadı.", 'The record of this span was not found.'],
    [result({ outcome: 'ambiguous' }), 'birden çok dosya var', 'several files with this name'],
    [result({ outcome: 'backend-error' }), 'Kod bağlantısı alınamadı.', 'Could not get the code link.'],
  ])('sonuç cümlesi TR + EN: $outcome', async (r, trText, enText) => {
    api.codeLink.mockResolvedValue(r);
    await show(span({ attributes: ATTRS }));
    await click();
    expect(host.textContent).toContain(trText);
    act(() => setUserLang('en'));
    expect(host.textContent).toContain(enText);
    expect(host.textContent).toContain('Code location: ');
    expect(vi.mocked(window.open).mock.calls.length).toBe(r.url ? 1 : 0);
  });

  it('kod satırları: hata satırı vurgulu, yeni sekme kendiliğinden açılmaz', async () => {
    api.codeLink.mockResolvedValue(result({
      url: 'https://scm.example.invalid/x', path: 'src/OrderService.java', version: '1.4.2', commit: 'c0ffee0012345678',
      code: { from: 129, line: 130, lines: ['    var o = load(id);', '    throw new IllegalStateException();', '  }'] },
    }));
    await show(span({ attributes: ATTRS }));
    expect(host.querySelector('pre')).toBeNull();
    await click();
    expect([...host.querySelectorAll('.cm-md-code-no')].map(e => e.textContent)).toEqual(['129', '130', '131']);
    const hl = host.querySelectorAll('.cm-md-code-line.hl');
    expect(hl.length).toBe(1);
    expect(hl[0].textContent).toContain('throw new IllegalStateException();');
    expect(hl[0].textContent).toContain('İşaretli satır:');
    expect(host.querySelector('.cm-md-code-file')!.textContent).toBe('src/OrderService.java:129-131');
    expect(window.open).not.toHaveBeenCalled();
    expect(host.querySelector('a')!.textContent).toBe("DevOps'ta aç");
    act(() => setUserLang('en'));
    expect(host.querySelector('a')!.textContent).toBe('Open in DevOps');
    expect(host.textContent).toContain('Highlighted line:');
  });

  it('istek düşerse düz cümle', async () => {
    api.codeLink.mockRejectedValue(new Error('500'));
    await show(span({ attributes: ATTRS }));
    await click();
    expect(host.textContent).toContain('Kod bağlantısı alınamadı.');
  });
});
