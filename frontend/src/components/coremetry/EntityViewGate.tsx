// EntityViewGate — v0.10.2498: /service, /endpoint, /pod rotalarının görünüm
// kapısı (karar: lib/entityView pickEntityView).
//
// Kurulum anahtarı KAPALIYKEN kapı yalnız klasik sayfayı döndürür: DOM düğümü,
// istek, tembel parça eklemez (EntityViewGate.test "kapalı = aynı"). Açıkken
// yeni sayfa tembel parçadır (features/entityTrio); App'in üst Suspense'i
// RouteSkeleton'ı çizer.
//
// Bu dosya GİRİŞ PAKETİNDE (App.tsx rota tablosu): yalnız lib/entityView + tembel import;
// düğme / radix taşımaz (bundle-budget "ilk yükte yasak kaynak"). Görünür geçiş
// bağlantısı ayrı dosyada: EntityViewSwitch.tsx (sayfa parçalarında).
import { lazy, type ReactNode } from 'react';
import { useSearchParams } from 'react-router';
import {
  entityViewAvailable, pickEntityView, useEntityTrioEnabled, useEntityViewPref, type EntityViewKind,
} from '@/lib/entityView';

const EntityTrio = lazy(() => import('@/features/entityTrio'));

export function EntityViewGate({ kind, children }: { kind: EntityViewKind; children: ReactNode }) {
  const on = useEntityTrioEnabled();
  if (!on) return children;
  return <GateOn kind={kind}>{children}</GateOn>;
}

function GateOn({ kind, children }: { kind: EntityViewKind; children: ReactNode }) {
  const pref = useEntityViewPref();
  const [sp] = useSearchParams();
  if (pickEntityView(true, pref, entityViewAvailable(kind, sp)) === 'classic') return children;
  return <EntityTrio kind={kind} />;
}
