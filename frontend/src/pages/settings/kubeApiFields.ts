// kubeApiFields — SAF: "OpenShift API" bölümünün form alanları, PUT gövdesi ve
// "Dene" sonucunun cümleleri. Kural sunucuda: internal/thanos/kube_api.go.
import type { ClusterKubeApiTestResult, KubeErrorCode, ThanosClusterInput, ThanosClusterSnapshot } from '@/lib/types';
import { uiT } from '@/lib/i18n';
import { humanize } from './shared';
import { normalizeAPIServerURL, splitUrlList } from './clusterArgoFields';

export interface KubeApiFields {
  kubeApiEnabled: boolean;
  kubeApiToken: string; // yalnız YENİ token; '' = saklı kalsın
  kubeApiHasToken: boolean;
  kubeApiClearToken: boolean;
  kubeApiTokenRef: string;
  kubeApiTokenResolved: boolean;
  kubeApiTokenError: string;
  kubeApiCaCert: string;
  kubeApiInsecure: boolean;
  /** false = satırı eski pod yanıtladı, form saklı değeri görmedi: bölüm
   *  düzenlenemez ve alanlar PUT'a gitmez (boş göndermek saklıyı silerdi). */
  kubeApiKnown: boolean;
  /** Saklı token'ın ait olduğu adres (kanonik). */
  savedKubeApiAddress: string;
}

export const EMPTY_KUBE_API: KubeApiFields = {
  kubeApiEnabled: false, kubeApiToken: '', kubeApiHasToken: false, kubeApiClearToken: false,
  kubeApiTokenRef: '', kubeApiTokenResolved: false, kubeApiTokenError: '',
  kubeApiCaCert: '', kubeApiInsecure: false, kubeApiKnown: true, savedKubeApiAddress: '',
};

/** Bağlanılacak adres: listenin ilk satırı, sunucunun kaydedeceği biçimde. */
export function kubeApiAddress(apiServerUrls: string): string {
  const first = splitUrlList(apiServerUrls)[0] ?? '';
  const n = normalizeAPIServerURL(first);
  return n.ok ? n.value : '';
}

/** Erişim açıkken ilk adres şifresizse true: token http:// üzerinden gönderilmez. */
export const kubeApiNeedsHttps = (v: KubeApiFields, apiServerUrls: string): boolean =>
  v.kubeApiKnown && v.kubeApiEnabled && kubeApiAddress(apiServerUrls).startsWith('http://');

export function kubeApiFromSnapshot(c: ThanosClusterSnapshot): KubeApiFields {
  return {
    kubeApiEnabled: !!c.kubeApiEnabled, kubeApiToken: '', kubeApiHasToken: !!c.kubeApiHasToken, kubeApiClearToken: false,
    kubeApiTokenRef: c.kubeApiTokenRef || '', kubeApiTokenResolved: !!c.kubeApiTokenResolved, kubeApiTokenError: c.kubeApiTokenError || '',
    kubeApiCaCert: c.kubeApiCaCert || '', kubeApiInsecure: !!c.kubeApiInsecure,
    kubeApiKnown: typeof c.kubeApiEnabled === 'boolean',
    savedKubeApiAddress: kubeApiAddress((c.apiServerUrls ?? []).join('\n')),
  };
}

export function kubeApiToInput(v: KubeApiFields): Partial<ThanosClusterInput> {
  if (!v.kubeApiKnown) return {};
  return {
    kubeApiEnabled: v.kubeApiEnabled,
    kubeApiToken: v.kubeApiToken,
    kubeApiTokenRef: v.kubeApiTokenRef.trim(),
    kubeApiCaCert: v.kubeApiCaCert.trim(),
    kubeApiInsecure: v.kubeApiInsecure,
    // Yeni token yazıldıysa o geçer; silme isteği gereksiz.
    kubeApiClearToken: (v.kubeApiClearToken && !v.kubeApiToken.trim()) || undefined,
  };
}

export interface KubeLine { text: string; ok: boolean }

const ERROR_KEYS: Record<KubeErrorCode, string> = {
  disabled: 'ui.m.k8sErr.disabled', off: 'ui.m.k8sErr.off', table: 'ui.m.k8sErr.table', store: 'ui.m.k8sErr.store',
  waiting: 'ui.m.k8sErr.waiting', api_error: 'ui.m.k8sErr.api_error', unreachable: 'ui.m.k8sErr.unreachable',
  no_permission: 'ui.m.k8sErr.no_permission', token_expired: 'ui.m.k8sErr.token_expired', unknown_ca: 'ui.m.k8sErr.unknown_ca',
  redirect: 'ui.m.k8sErr.redirect', token_ref: 'ui.m.k8sErr.token_ref', no_address: 'ui.m.k8sErr.no_address',
  cert_host: 'ui.m.k8sErr.cert_host', cert_expired: 'ui.m.k8sErr.cert_expired', not_tls: 'ui.m.k8sErr.not_tls', dns: 'ui.m.k8sErr.dns',
  timeout: 'ui.m.k8sErr.timeout', refused: 'ui.m.k8sErr.refused', bad_token: 'ui.m.k8sErr.bad_token', bad_ca: 'ui.m.k8sErr.bad_ca',
};

/** Hata kodu → arayüz dilinde neden; bilinmeyen kodda '' (çağıran sunucunun metnine düşer). */
export function kubeErrorText(code?: string, status?: number): string {
  if (!code || !Object.hasOwn(ERROR_KEYS, code)) return '';
  // Sunucu 403'ü durum koduyla yollar; kodsuz geldiyse token hiç olmayabilir.
  const text = uiT(code === 'no_permission' && !status ? 'ui.m.k8sErr.no_token' : ERROR_KEYS[code as KubeErrorCode]);
  return status ? `${text} (HTTP ${status})` : text;
}

/** "Dene" isteği reddedildi: gövdede kod varsa kod konuşur, yoksa sunucunun metni. */
export function kubeTestFailure(err: unknown): KubeLine {
  let code: string | undefined; let status: number | undefined;
  try {
    const j = JSON.parse((err instanceof Error ? err.message : String(err)).replace(/^HTTP \d+:\s*/, '')) as { errorCode?: string; status?: number };
    code = j?.errorCode; status = j?.status;
  } catch { /* gövde JSON değil: ham metin */ }
  return { text: kubeErrorText(code, status) || humanize(err), ok: false };
}

/** "Dene" yalnız olayları yoklar: genel hata varsa o, yoksa tek satır. */
export function kubeAccessLines(res: ClusterKubeApiTestResult): KubeLine[] {
  const ev = res.access.find(a => a.resource === 'events');
  if (ev?.ok) return [{ text: uiT('ui.m.kubeReadable', { a: uiT('ui.m.kubeResEvents') }), ok: true }];
  const why = kubeErrorText(ev?.errorCode, ev?.status) || kubeErrorText(res.errorCode, res.status)
    || ev?.error || res.error || (ev?.status ? `HTTP ${ev.status}` : '?');
  return [{ text: uiT('ui.m.kubeFailed', { a: uiT('ui.m.kubeResEvents'), b: why }), ok: false }];
}
