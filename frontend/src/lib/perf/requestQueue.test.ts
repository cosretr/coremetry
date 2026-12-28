import { describe, it, expect } from 'vitest';
import { requestQueue } from './requestQueue';

const tick = () => new Promise(r => setTimeout(r, 0));

describe('requestQueue', () => {
  it('aynı anda en çok max iş koşar, sıra korunur, hata sırayı kilitlemez', async () => {
    const run = requestQueue(2);
    let active = 0, peak = 0;
    const started: number[] = [];
    const jobs = [0, 1, 2, 3, 4].map(i => run(async () => {
      started.push(i); active++; peak = Math.max(peak, active);
      await tick(); active--;
      if (i === 1) throw new Error('bozuk');
      return i;
    }));
    const done = await Promise.allSettled(jobs);
    expect(peak).toBe(2);
    expect(started).toEqual([0, 1, 2, 3, 4]);
    expect(done.map(d => d.status)).toEqual(['fulfilled', 'rejected', 'fulfilled', 'fulfilled', 'fulfilled']);
  });

  it('sırada beklerken iptal edilen iş başlamaz, ardındaki koşar', async () => {
    const run = requestQueue(1);
    const ran: string[] = [];
    let free = () => {};
    const first = run(() => new Promise<void>(r => { free = r; }));
    const ac = new AbortController();
    const dropped = run(async () => { ran.push('iptal'); }, ac.signal);
    const last = run(async () => { ran.push('son'); });
    ac.abort();
    await expect(dropped).rejects.toBeDefined();
    free();
    await Promise.all([first, last]);
    expect(ran).toEqual(['son']);
  });
});
