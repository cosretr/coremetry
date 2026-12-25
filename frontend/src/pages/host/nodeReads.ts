// nodeReads — /hosts node okumasının eşzamanlılık sınırı. Clusters sayfası tek
// seçili cluster'ı okur, /hosts hepsini: her okuma sunucuda ~15 Thanos sorgusu
// açtığından cluster'lar sırayla, en çok NODE_READS_MAX tanesi aynı anda.
export const NODE_READS_MAX = 2;

/** En çok `max` iş aynı anda; gerisi sırada bekler. Sıradayken iptal edilen iş hiç başlamaz. */
export function createLimiter(max: number) {
  let active = 0;
  const waiting: (() => void)[] = [];
  const release = () => {
    active--;
    waiting.shift()?.();
  };
  return <T>(fn: () => Promise<T>, signal?: AbortSignal): Promise<T> => new Promise<T>((resolve, reject) => {
    const start = () => {
      signal?.removeEventListener('abort', drop);
      active++;
      fn().then(resolve, reject).finally(release);
    };
    const drop = () => {
      const i = waiting.indexOf(start);
      if (i >= 0) waiting.splice(i, 1);
      reject(new DOMException('aborted', 'AbortError'));
    };
    if (signal?.aborted) drop();
    else if (active < max) start();
    else {
      waiting.push(start);
      signal?.addEventListener('abort', drop, { once: true });
    }
  });
}
