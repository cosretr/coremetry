// requestQueue — aynı anda en çok `max` iş. HTTP/2'de tarayıcı sınır koymaz:
// 24 karoluk bir ekran 24 sorguyu depoya birden yollardı. Sırada beklerken
// iptal edilen iş (sinyal) hiç başlamaz ve yer tutmaz.
export type RunQueued = <T>(job: () => Promise<T>, signal?: AbortSignal) => Promise<T>;

export function requestQueue(max: number): RunQueued {
  let active = 0;
  const waiting: (() => void)[] = [];
  const release = () => { active--; waiting.shift()?.(); };
  return async (job, signal) => {
    if (active >= max) {
      await new Promise<void>((resolve, reject) => {
        const start = () => { signal?.removeEventListener('abort', cancel); resolve(); };
        const cancel = () => {
          const i = waiting.indexOf(start);
          if (i >= 0) waiting.splice(i, 1);
          reject(signal?.reason ?? new DOMException('Aborted', 'AbortError'));
        };
        if (signal?.aborted) { cancel(); return; }
        signal?.addEventListener('abort', cancel, { once: true });
        waiting.push(start);
      });
    }
    active++;
    try { return await job(); } finally { release(); }
  };
}
