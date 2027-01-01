// AiKeyField — v0.10.2496 (operatör, 2026-11-29: "daha önce kaydettiğim apikeyleri de
// görüntülenebilir yap, göz işareti gibi; istersem kopyalayabileyim"). Settings › CoSRE'nin
// API anahtarı alanı: bugünkü password alanı AYNEN (boş başlar, boş = saklı korunur, yazılan
// aynen gider) + kayıtlı anahtar varsa ve kullanıcı admin ise etiket satırında göz ve kopyala.
//
// "Secrets in Settings" kuralının dar istisnası (DECISIONS 2026-11-29): anahtar ayar yanıtında
// YOK; yalnız tıklanınca POST /api/settings/ai/key-reveal'dan gelir (her çağrı audit satırı).
// Gelen anahtar yalnız bu bileşenin yerel durumunda yaşar — React Query / depo / localStorage
// yok; gizleyince, 30 sn sonra, kayıt değişince ve bileşen sökülünce (sekme / diyalog kapanınca)
// silinir. Gösterilirken alan salt okunur: formun taslak değeri (value) hiç değişmez, yani
// "Kaydet" gösterilen anahtarı geri yazmaz.
//
// Kopyala ekranda göstermeden çalışır (getir → lib/clipboard: writeText, reddederse execCommand).
// İkisi de olmazsa (izin, odak, güvensiz bağlam) anahtar alanda gösterilip SEÇİLİR.
//
// v0.10.2539 (operatör, 2026-12-04) — aynı alan DevOps PAT'i için de kullanılır (`fetcher` +
// `labels`; Settings › Kod entegrasyonu, POST /api/settings/devops/pat-reveal). Davranış aynı.
import { apiErrorText } from '@/lib/apiErrorText';
import { useEffect, useRef, useState } from 'react';
import { Check, Copy, Eye, EyeOff } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Field, type FieldProps } from '@/components/coremetry/Field';
import { useAuthRole } from '@/components/AuthProvider';
import { api } from '@/lib/api';
import { copyToClipboard } from '@/lib/clipboard';
import type { AIKeyRevealTarget } from '@/lib/types';

export const KEY_AUTO_HIDE_MS = 30_000;

export interface AiKeyFieldProps extends Omit<FieldProps, 'type' | 'readOnly' | 'ref' | 'value'> {
  /** Formun taslağı (yeni anahtar); gösterim bunu DEĞİŞTİRMEZ. */
  value: string;
  /** Hangi kayıtlı anahtar: küresel sağlayıcı anahtarı ya da tek profil (`fetcher` yoksa zorunlu). */
  target?: AIKeyRevealTarget;
  /** v0.10.2539 — başka bir kayıtlı sır (DevOps PAT'i): değeri getiren çağrı. Verilirse `target` okunmaz. */
  fetcher?: () => Promise<string | undefined>;
  /** v0.10.2539 — düğme adları (varsayılan: "anahtar" metinleri). */
  labels?: { show: string; hide: string; copy: string };
  /** Sunucuda kayıtlı anahtar var mı (hasKey). */
  stored: boolean;
}

export function AiKeyField({ target, fetcher, labels, stored, value, labelAside, error, ...field }: AiKeyFieldProps) {
  const admin = useAuthRole() === 'admin';
  const canReveal = stored && admin;
  const [shown, setShown] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const hideTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const copiedTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const selectNext = useRef(false);
  const alive = useRef(true);

  const hide = () => { clearTimeout(hideTimer.current); setShown(null); };
  const show = (key: string) => {
    clearTimeout(hideTimer.current);
    setShown(key);
    hideTimer.current = setTimeout(() => { setShown(null); setErr(null); }, KEY_AUTO_HIDE_MS);
  };
  useEffect(() => {
    alive.current = true;
    return () => { alive.current = false; clearTimeout(hideTimer.current); clearTimeout(copiedTimer.current); };
  }, []);
  // Kayıt değişti (anahtar silindi; yeni anahtar kaydedildi → form taslağı sıfırlar): gösterilen bayat.
  useEffect(() => { clearTimeout(hideTimer.current); setShown(null); }, [stored, value]);
  useEffect(() => {
    if (shown !== null && selectNext.current) { selectNext.current = false; input.current?.focus(); input.current?.select(); }
  }, [shown]);

  const fetchKey = async (): Promise<string | null> => {
    setBusy(true);
    try {
      // JSON olmayan 200 (eski pod → SPA catch-all) request()'ten undefined döner.
      const key = fetcher ? await fetcher() : target ? (await api.revealAIKey(target))?.apiKey : undefined;
      if (!key) throw new Error('Sunucu anahtar döndürmedi.');
      return alive.current ? key : null;
    } catch (e) {
      if (alive.current) setErr(apiErrorText(e));
      return null;
    } finally {
      if (alive.current) setBusy(false);
    }
  };
  const toggle = async () => {
    setErr(null);
    if (shown !== null) { hide(); return; }
    const key = await fetchKey();
    if (key !== null) show(key);
  };
  const copy = async () => {
    setErr(null);
    const key = shown ?? await fetchKey();
    if (key === null) return;
    const ok = await copyToClipboard(key);
    if (!alive.current) return;
    if (ok) {
      setCopied(true);
      clearTimeout(copiedTimer.current);
      copiedTimer.current = setTimeout(() => setCopied(false), 1500);
      return;
    }
    if (shown !== null) { input.current?.focus(); input.current?.select(); }
    else { selectNext.current = true; show(key); }
    setErr('Panoya yazılamadı; anahtar alanda seçildi — Ctrl/⌘+C ile kopyalayın.');
  };

  const revealLabel = shown !== null ? (labels?.hide ?? 'Anahtarı gizle') : (labels?.show ?? 'Kayıtlı anahtarı göster');
  const copyLabel = copied ? 'Kopyalandı' : (labels?.copy ?? 'Kayıtlı anahtarı kopyala');
  const buttons = canReveal ? (
    <span className="inline-flex items-center gap-0.5 self-center">
      <Button variant="ghost" size="icon-xs" aria-label={revealLabel} title={revealLabel} aria-pressed={shown !== null}
        disabled={busy} className="text-muted-foreground" onClick={() => void toggle()}>
        {shown !== null ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
      </Button>
      <Button variant="ghost" size="icon-xs" aria-label={copyLabel} title={copyLabel} data-copied={copied ? '' : undefined}
        disabled={busy} className="text-muted-foreground data-[copied]:text-status-ok" onClick={() => void copy()}>
        {copied ? <Check aria-hidden="true" /> : <Copy aria-hidden="true" />}
      </Button>
    </span>
  ) : null;

  return (
    <Field {...field} ref={input} type={shown !== null ? 'text' : 'password'} value={shown ?? value} readOnly={shown !== null}
      labelAside={labelAside || buttons ? <>{labelAside}{buttons}</> : undefined} error={err ?? error} />
  );
}
