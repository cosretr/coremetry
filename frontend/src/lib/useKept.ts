import { useCallback, useRef, useState } from 'react';

// useKept — elle yazılmış fetch adalarının bekleme dili (React Query'li okumada
// keepPreviousData + isPlaceholderData aynı işi görür). Aynı KONUDA (identity) yeni
// okuma sürerken eski veri kalır ve `busy` olur; konu değişince veri aynı render'da
// boşalır, yani önceki servisin satırları başka servisin altında görünmez.
//   data: undefined = ilk okuma / hatadan sonra yeniden deneme, null = okunamadı.
// Geç gelen eski yanıt yazılmaz.
export interface KeptRun<T> {
  live: () => boolean;
  done: (data: T | null) => void;
  cancel: () => void;
}

export function useKept<T>(identity: string) {
  const [held, setHeld] = useState<{ id: string; data: T | null } | undefined>(undefined);
  const [running, setRunning] = useState(false);
  const runRef = useRef(0);
  const begin = useCallback((): KeptRun<T> => {
    const run = ++runRef.current;
    const live = () => runRef.current === run;
    setRunning(true);
    return {
      live,
      done: data => {
        if (!live()) return;
        setHeld({ id: identity, data });
        setRunning(false);
      },
      cancel: () => {
        if (!live()) return;
        runRef.current++;
        setRunning(false);
      },
    };
  }, [identity]);
  const own = held?.id === identity ? held.data : undefined;
  const data = own === null && running ? undefined : own;
  return { data, busy: running && data != null, begin };
}
