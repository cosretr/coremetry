import { describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router';
import { EvidenceCard } from './EvidenceCard';
import type { ChatEvidence } from '@/lib/types';

const red = { spans: 1, rate: 1, errorRate: 1, p95Ms: 1, p99Ms: 1 };
const ev: ChatEvidence = { question: 'root_cause', service: 'svc-a', rangeS: 3600, red: { current: red, baseline: red }, problems: [], changes: [], logPatterns: [], verdict: 'x' };
const html = (e: ChatEvidence) => renderToStaticMarkup(<MemoryRouter><EvidenceCard ev={e} /></MemoryRouter>);

// Tarayıcıda görüldü (2027-01-02): "dün 22-23" sorusunun kartı "son 1 sa / Şimdi" diyordu.
describe('EvidenceCard penceresi', () => {
  it('geçmiş pencerede saat yazar, "şimdi" demez', () => {
    const h = html({ ...ev, window: '01/01 cuma 22:00–23:00' });
    expect(h).toContain('22:00–23:00');
    expect(h).toMatch(/Bu aralık|This window/);
    expect(h).not.toMatch(/>Şimdi<|>Now</);
  });
  it('canlı pencerede eski hâli korunur', () => {
    expect(html(ev)).toMatch(/>Şimdi<|>Now</);
  });
});
