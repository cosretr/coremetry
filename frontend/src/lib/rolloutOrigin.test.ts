// rolloutOrigin.test.ts — v0.10.1445 — operatör: "KSM dedektörü doğru mu".
// Rollouts satırının git kaynağı rozeti: yalnız sapmada (rollback (git) /
// redeploy (older)); forward / unknown / origin yok → tabloda rozet YOK.
// Rozet kelimesi İngilizce (v0.10.1421 kuralı), ipucu prev → new revizyonu taşır.
import { describe, it, expect, beforeAll } from 'vitest';
import { originBadge, originLabel, originTitle, originAppLine, shortGitRevision, changeKindTitle, statusTitle } from './rolloutRow';
import { loadEnCatalog } from './i18n';
import type { RolloutOrigin } from './types';

const TR = /[çğıöşüÇĞİÖŞÜ]|tamamland|geri al|devral|takıld|sürüyor|ilk gözlem|bilinmiyor/;

const base: RolloutOrigin = {
  kind: 'rollback', confidence: 95, basis: 'argocd_webhook',
  reason: 'Argo re-pointed to an earlier synced revision and Kubernetes re-activated the known ReplicaSet',
  prevRevision: '4b7d0aa3c1d2e3f4', newRevision: '9f3c2e1b0a9b8c7d', firstSyncedAt: Date.UTC(2026, 9, 18, 9, 12),
  prevTag: '2026.10.18.3', newTag: '2026.10.17.1', tagOrder: 'older',
  app: { instanceId: 'argo-main', appNamespace: 'argocd', appName: 'shop-checkout-prod', matchClass: 'exact' },
  automated: true, historyDepth: 7,
};

describe('v0.10.1445 — originBadge', () => {
  it.each<[string, string | null, string | null]>([
    ['rollback', 'Rollback (git)', 'danger'],
    ['redeploy_older', 'Redeploy (older)', 'warning'],
    ['forward', null, null],
    ['unknown', null, null],
  ])('%s → %s', (kind, label, tone) => {
    const b = originBadge({ origin: { ...base, kind } });
    if (label === null) { expect(b).toBeNull(); return; }
    expect(b?.label).toBe(label);
    expect(b?.tone).toBe(tone);
    expect(b?.label).not.toMatch(TR);
  });

  it('origin yok (v1 satırı / Argo kapalı) → rozet yok', () => {
    expect(originBadge({})).toBeNull();
  });

  it('etiketler İngilizce', () => {
    for (const k of ['rollback', 'redeploy_older', 'forward', 'unknown', 'weird']) expect(originLabel(k)).not.toMatch(TR);
  });
});

describe('v0.10.1445 — originTitle', () => {
  it('rollback: prev → new kısa sha + ilk senkron + güven + gerekçe', () => {
    const t = originTitle(base);
    expect(t).toContain('4b7d0aa → 9f3c2e1');
    expect(t).toContain('18.10.2026');
    expect(t).toContain('güven %95');
    expect(t).toContain(base.reason);
  });

  it('redeploy_older: imaj tag yönü', () => {
    const t = originTitle({ ...base, kind: 'redeploy_older', confidence: 70, firstSyncedAt: undefined });
    expect(t).toContain('4b7d0aa → 9f3c2e1');
    expect(t).toContain('2026.10.18.3 → 2026.10.17.1');
  });

  // 2026-12-18 — Operator-reported ("rollback'ler hatalı gibi"): Argo eski bir
  // senkron revizyonuna döndü ama KSM rollback görmedi → sunucu artık
  // redeploy_older gönderir (eskiden rollback / 75). İpucu "yeni git
  // revizyonu (daha önce senkronlanmamış)" DEMEZ: revizyon daha önce senkronlandı.
  describe('redeploy_older + ilk senkron (Argo geri döndü, KSM rollback görmedi)', () => {
    beforeAll(async () => { await loadEnCatalog(); });
    const o: RolloutOrigin = {
      ...base, kind: 'redeploy_older', confidence: 60,
      // config satırının sunucu gerekçesi (origin.go kural 4): imaj aynı; dedektör
      // imajı değişmeyen bilinen-ReplicaSet dönüşünü de config yazar.
      reason: 'Argo re-pointed to an earlier synced revision; Kubernetes change type "config": the image is unchanged (the pod template may have returned to an earlier one), so no older build was deployed and this is not a confirmed version rollback (history depth 7)',
    };
    it('rozet "Rollback (git)" değil, uyarı tonunda "Redeploy (older)"', () => {
      const b = originBadge({ origin: o });
      expect(b?.label).toBe('Redeploy (older)');
      expect(b?.tone).toBe('warning');
    });
    it('TR ipucu', () => {
      const t = originTitle(o, 'tr');
      expect(t).toContain('Argo daha önce senkronlanmış bir revizyona döndü: 4b7d0aa → 9f3c2e1 (ilk senkron ');
      expect(t).toContain('eski bir revizyon yeniden deploy edildi; teyitli geri alma değil');
      // İpucu başı "Kubernetes geri alma görmedi" DEMEZ: config satırında
      // Kubernetes bilinen ReplicaSet'e dönüşü görmüş olabilir (imaj aynı).
      expect(t).not.toContain('Kubernetes geri alma kaydetmedi');
      expect(t).not.toContain('daha önce senkronlanmamış');
      expect(t).toContain('güven %60');
    });
    it('EN ipucu', () => {
      const t = originTitle(o, 'en');
      expect(t).toContain('Argo returned to a previously synced revision: 4b7d0aa → 9f3c2e1 (first synced ');
      expect(t).toContain('an earlier revision was redeployed; not a confirmed rollback');
      expect(t).not.toContain('Kubernetes did not record a rollback');
      expect(t).not.toContain('not synced before');
    });
  });

  // 2026-12-18 — dedektör, imajı değişmeyen "bilinen revizyona dönüş"ü artık
  // config yazar; tür ipuçları bunu söyler.
  describe('tür ipuçları: aynı imajla önceki şablona dönüş config\'tir', () => {
    beforeAll(async () => { await loadEnCatalog(); });
    it('config', () => {
      expect(changeKindTitle('config', 'tr')).toContain('aynı imajla önceki şablona dönüş');
      expect(changeKindTitle('config', 'en')).toContain('return to an earlier template with the same image');
    });
    it('rollback', () => {
      expect(changeKindTitle('rollback', 'tr')).toContain('imaj değişti ya da okunamadı');
      expect(changeKindTitle('rollback', 'en')).toContain('the image changed or could not be read');
    });
    // Dedektör (R2 kenarı) nesil artışı olmadan eski şablona yakınsayan açık
    // olayı da superseded kapatır: ipucu "yerini daha yeni bir nesil aldı"ya
    // indirgenmez.
    it('superseded (v2 satırı)', () => {
      expect(statusTitle('superseded', true, 'tr')).toContain('önceki şablona dönüldü');
      expect(statusTitle('superseded', true, 'en')).toContain('returned to the earlier template');
    });
  });

  it('kanıt yok: güven yazılmaz, gerekçe gelir', () => {
    const t = originTitle({ kind: 'unknown', confidence: 0, basis: 'none', reason: 'no Argo sync matched this rollout (±5m); git source unknown' });
    expect(t).not.toContain('güven');
    expect(t).toContain('no Argo sync matched');
  });

  it('app satırı + kısa revizyon', () => {
    expect(originAppLine(base)).toBe('argocd/shop-checkout-prod (exact) · auto-sync · geçmiş 7 senkron');
    expect(shortGitRevision('v1.2.3')).toBe('v1.2.3');
    expect(shortGitRevision('')).toBe('?');
  });
});
