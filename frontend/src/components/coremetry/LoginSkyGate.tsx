// LoginSkyGate — /login rotasının kabı: sayfa paketi inerken de gökyüzünün koyu zemini durur (lib/useLoginSky).
import { Suspense, type ReactNode } from 'react';
import { useLoginSky } from '@/lib/useLoginSky';

export function LoginSkyGate({ children }: { children: ReactNode }) {
  useLoginSky();
  return <Suspense fallback={null}>{children}</Suspense>;
}
