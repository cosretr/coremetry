// @vitest-environment jsdom
// O9: belge dili tr iken büyük harfli başlıktaki İngilizce terim noktalı İ almaz.
// CSS uppercase jsdom'da çalışmaz; her metin parçası kendi lang'iyle büyütülür.
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { ReactNode } from 'react';
import { enTerms } from './enTerms';
import { PanelTitle } from '@/components/ui/PanelTitle';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { SectionTitle } from '@/pages/settings/shared';

function upper(node: ReactNode): string {
  const host = document.createElement('div');
  host.lang = 'tr';
  host.innerHTML = renderToStaticMarkup(<>{node}</>);
  const w = document.createTreeWalker(host, NodeFilter.SHOW_TEXT);
  let out = '';
  while (w.nextNode()) out += w.currentNode.textContent!.toLocaleUpperCase(w.currentNode.parentElement!.closest('[lang]')!.getAttribute('lang')!);
  return out;
}

describe('enTerms', () => {
  // 152 sayfanın büyük harf taramasında İngilizce terim taşıyan başlıklar.
  it.each([
    ['Lag — servis / client', 'LAG — SERVİS / CLIENT'],
    ['Produce — kayıt /sn (topic)', 'PRODUCE — KAYIT /SN (TOPIC)'],
    ['Consume — kayıt /sn (topic)', 'CONSUME — KAYIT /SN (TOPIC)'],
    ['Hata % (topic · yön)', 'HATA % (TOPIC · YÖN)'],
    ['p95 gecikme (topic · yön)', 'P95 GECİKME (TOPIC · YÖN)'],
    ['Consumer lag (en kötü partition)', 'CONSUMER LAG (EN KÖTÜ PARTITION)'],
    ['Partition atama süresi', 'PARTITION ATAMA SÜRESİ'],
    ['Partition başına lag (en yüksek 10)', 'PARTITION BAŞINA LAG (EN YÜKSEK 10)'],
    ['Atanmış partition', 'ATANMIŞ PARTITION'],
    ['Windows sayaçları', 'WINDOWS SAYAÇLARI'],
    ['Windows servisleri', 'WINDOWS SERVİSLERİ'],
    ["Endpoint'ler (ayrıntı)", "ENDPOINT'LER (AYRINTI)"],
    ['Servis · Endpoint · Pod sayfaları', 'SERVİS · ENDPOINT · POD SAYFALARI'],
    ['İlgili exception grupları', 'İLGİLİ EXCEPTION GRUPLARI'],
    ['Yeni exception imzaları (12)', 'YENİ EXCEPTION İMZALARI (12)'],
  ])('%s', (text, want) => {
    expect(upper(enTerms(text))).toBe(want);
    expect(upper(<PanelTitle>{text}</PanelTitle>)).toBe(want);
    expect(upper(<SectionHead title={text} />)).toBe(want);
    expect(upper(<SectionTitle>{text}</SectionTitle>)).toBe(want);
  });

  it('Türkçe sözcük ve metin olmayan içerik aynen döner', () => {
    for (const t of ['Kök disk', 'İstemci I/O oranı', 'Gecikme dağılımı', 'istemci']) expect(enTerms(t)).toBe(t);
    const el = <b>topic</b>;
    expect(enTerms(el)).toBe(el);
  });

  it('tümüyle İngilizce bölüm başlığı lang="en" alır', () => {
    expect(upper(<SectionTitle lang="en">Thinking mode per surface</SectionTitle>)).toBe('THINKING MODE PER SURFACE');
  });
});
