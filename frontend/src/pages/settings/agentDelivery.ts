// agentDelivery — "Veri gitmiyor" durumunun nedeni, düz cümleyle. Girdi ajanın
// bildirdiği ham hata (hostagent/internal/delivery); kurulum komutunun yazdığı
// cümlelerle aynı ayrım (hostagent/internal/probe/explain.go).
import type { OpampAgent, OpampDelivery } from '@/lib/types';
import type { Status } from '@/lib/statusTone';

export interface DeliveryReason { why: string; next: string }

const RULES: { re: RegExp; why: string; next: string }[] = [
  { re: /^proxy: |proxyconnect|proxy authentication/i, why: 'Vekil sunucu bağlantıyı kurmuyor.',
    next: 'Vekil sunucu adresini ve Collector adresine izin verdiğini denetleyin.' },
  { re: /no such host|name resolver|produced zero addresses|getaddrinfo/i, why: 'Sunucu, Collector adresini çözemiyor (DNS).',
    next: 'Sunucunun DNS ayarını denetleyin. Adres yanlışsa sunucudaki agent.yaml dosyasında düzeltip servisi yeniden başlatın; yeni paket kurulu adresi değiştirmez.' },
  { re: /unknown authority|certificate is not trusted/i, why: 'Sunucu, Collector\'ın sertifikasını tanımıyor.',
    next: 'Kurum sertifikasını Kurulum bölümüne ekleyin, yeni paket indirip sunucuda aynı komutu çalıştırın. Elle kurulmuş sunucuda sertifikayı agent.yaml\'daki gateway.ca_file dosyasına ekleyin.' },
  { re: /certificate is valid for|IP SANs/i, why: 'Collector\'ın sertifikası bu adres için düzenlenmemiş.',
    next: 'Adresin sertifikadaki adla aynı yazıldığını denetleyin.' },
  { re: /certificate has expired|not yet valid/i, why: 'Collector\'ın sertifikası geçerli değil; süresi dolmuş olabilir.',
    next: 'Sertifikayı ve sunucunun saatini denetleyin.' },
  { re: /TLS handshake|tls: /i, why: 'Collector ile şifreli (TLS) bağlantı kurulamıyor.', next: 'Adresi ve portu denetleyin.' },
  { re: /\b(401|403)\b|unauthenticated|unauthorized|permission ?denied|forbidden/i, why: 'Collector bu sunucunun verisini kabul etmiyor.',
    next: 'Collector\'ın bu sunuculardan gelen veriyi kabul ettiğini denetleyin.' },
  { re: /\b404\b|\b405\b|unknown service|unimplemented|web page/i, why: 'Adres yanıt veriyor ama bir Collector değil.',
    next: 'Collector adresini ve portunu denetleyin.' },
  { re: /\b429\b|resource ?exhausted|too many requests|memory usage/i, why: 'Collector dolu, yeni veriyi geri çeviriyor.',
    next: 'Merkezi Collector\'ın bellek ve kuyruk durumunu denetleyin.' },
  { re: /\b50[0-4]\b/, why: 'Adres yanıt veriyor ama arkasındaki Collector çalışmıyor.', next: 'Merkezi Collector\'ın çalıştığını denetleyin.' },
  { re: /refused/i, why: 'Collector bağlantıyı reddediyor.', next: 'Collector\'ın çalıştığını ve portunun dinlendiğini denetleyin.' },
  { re: /deadline exceeded|timeout|timed out|did not properly respond|unreachable/i, why: 'Sunucu Collector\'a ulaşamıyor, yanıt gelmiyor.',
    next: 'Genellikle güvenlik duvarı bu adrese izin vermiyordur. Bu sunucudan Collector portuna izin verildiğini denetleyin.' },
];

export function deliveryReason(error: string | undefined): DeliveryReason {
  return RULES.find(r => r.re.test(error ?? ''))
    ?? { why: 'Merkezi Collector bu sunucunun verisini almıyor.', next: 'Collector\'ın çalıştığını ve bu sunucudan ulaşıldığını denetleyin.' };
}

export const DELIVERY_LABEL: Record<OpampDelivery, string> = {
  ok: 'Veri geliyor', waiting: 'İlk veri bekleniyor', failing: 'Veri gitmiyor',
};

/** "Sunucu ekle" penceresindeki sunucu satırı; null = ajanın genel durumu yazılır. */
export function joinState(a: OpampAgent): { status: Status; label: string } | null {
  if (a.health !== 'healthy' && a.health !== 'unknown' && a.health !== 'applying') return null;
  if (a.delivery === 'ok') return { status: 'ok', label: DELIVERY_LABEL.ok };
  // Başarısızlık 2 dakikayı aşmadan ajan sağlıklı kalır; "geliyor" denmez.
  if (a.delivery) return { status: 'info', label: DELIVERY_LABEL.waiting };
  return { status: 'ok', label: 'Bağlandı' };
}
