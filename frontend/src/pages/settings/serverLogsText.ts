// serverLogsText — SAF: sunucu logları kartının cümleleri (operatör: sayaç
// yığını değil, düz cümle). Settings çevrilmez, yalnız TR.
import { count } from '@/lib/format/number';
import type { ServerLogsStatus } from '@/lib/types';

const n = (v: number) => count(v, 'tr');

/** "14d" → "14 gün", "48h" → "48 saat". */
export function retentionText(v: string): string {
  const m = /^(\d+)([hd])$/.exec(v);
  return m ? `${m[1]} ${m[2] === 'd' ? 'gün' : 'saat'}` : v;
}

/** Şu an ne oluyor: tek cümle. */
export function serverLogsState(s: ServerLogsStatus): string {
  const { settings, table, pod } = s;
  if (!settings.enabled) return 'Kapalı. Sunucu ajanlarının logları ayrı tabloya yazılmıyor, öbür loglarla aynı yoldan gidiyor.';
  if (table.checked && !table.ready) {
    return `Açık, ama tablo bütün ClickHouse sunucularında hazır değil (${table.withTable}/${table.replicas}). `
      + 'Hazır olana dek loglar öbür loglarla aynı yoldan gidiyor; kayıp yok.';
  }
  if (!table.checked) return 'Açık. Tablonun durumu şu an okunamadı.';
  if (!pod.ingestRole) return 'Açık, tablo hazır. Logları başka podlar aldığı için gelen kayıt sayısı burada görünmez.';
  if (!pod.routing) return 'Açık, tablo hazır. Bu pod ayarı en geç 30 saniye içinde uygular.';
  if (pod.accepted === 0) return 'Açık, tablo hazır, ama bu poda henüz sunucu logu gelmedi.';
  return `Açık, loglar geliyor: bu pod başladığından beri ${n(pod.accepted)} kayıt aldı.`;
}

/** Yalnız sapma varsa görünen cümleler. `lost` = kayıt kayboldu ya da kaybolabilir. */
export function serverLogsWarnings({ pod }: ServerLogsStatus): { text: string; lost: boolean }[] {
  const out: { text: string; lost: boolean }[] = [];
  if (pod.queueFull > 0) out.push({ lost: true, text: `${n(pod.queueFull)} kayıt geri çevrildi: kuyruk doluydu.` });
  if (pod.writeFailed > 0) out.push({ lost: true, text: `${n(pod.writeFailed)} kayıt ClickHouse'a yazılamadı.` });
  const time = pod.tooOld + pod.future;
  if (time > 0) {
    out.push({ lost: false, text: `${n(time)} kayıt bu tabloya değil öbür logların yanına yazıldı: `
      + 'zamanı saklama süresinden eski ya da bir günden fazla ileride. Sunucuların saatini kontrol edin.' });
  }
  if (pod.fallback > 0) out.push({ lost: false, text: `${n(pod.fallback)} kayıt tablo bulunamadığı için öbür logların yanına yazıldı.` });
  return out;
}
