import { describe, it, expect } from 'vitest';
import { createLimiter } from './nodeReads';

const deferred = () => { let done!: () => void; const p = new Promise<void>(r => { done = r; }); return { p, done }; };
const flush = () => new Promise(r => setTimeout(r, 0));

describe('createLimiter', () => {
  it('en çok max iş; hata yuvayı bırakır, sıradaki başlar', async () => {
    const run = createLimiter(1);
    const a = deferred();
    const started: string[] = [];
    const first = run(async () => { started.push('a'); await a.p; throw new Error('down'); });
    const second = run(async () => { started.push('b'); return 2; });
    expect(started).toEqual(['a']);
    a.done();
    await expect(first).rejects.toThrow('down');
    await expect(second).resolves.toBe(2);
    expect(started).toEqual(['a', 'b']);
  });

  it('sıradayken iptal edilen iş hiç başlamaz, sırayı tıkamaz', async () => {
    const run = createLimiter(1);
    const a = deferred();
    const started: string[] = [];
    const ac = new AbortController();
    const first = run(async () => { await a.p; });
    const dropped = run(async () => { started.push('b'); }, ac.signal);
    const third = run(async () => { started.push('c'); });
    ac.abort();
    await expect(dropped).rejects.toThrow('aborted');
    a.done();
    await Promise.all([first, third]);
    await flush();
    expect(started).toEqual(['c']);
  });
});
