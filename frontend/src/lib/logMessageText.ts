// logMessageText — SAF: satırda gösterilecek mesaj (operatör onayı 2026-12-31,
// mockup trace-loglari-yazi). Gövde bütünüyle bir JSON nesnesiyse ve içinde dolu
// bir "message" / "msg" varsa yalnız o; aksi hâlde gövde AYNEN. Ham gövde satır
// açılınca ve ipucunda durur. Bozuk ya da kesik JSON'da tahmin yapılmaz.
// Aranan sözcük mesajda değil gövdenin başka alanındaysa ham gövde gösterilir:
// satırın neden eşleştiği görünür kalır.
const MAX = 200_000; // LogTable prettyMaybe ile aynı tavan

export function logMessageText(body: string, terms?: string[]): string {
  if (!body || body.length > MAX || body.trimStart()[0] !== '{') return body;
  try {
    const o = JSON.parse(body) as Record<string, unknown> | null;
    for (const k of ['message', 'msg']) {
      const v = o?.[k];
      if (typeof v !== 'string' || !v.trim()) continue;
      const shown = v.toLowerCase(); const raw = body.toLowerCase();
      return terms?.some(q => raw.includes(q.toLowerCase()) && !shown.includes(q.toLowerCase())) ? body : v;
    }
  } catch { /* JSON değil: gövde aynen */ }
  return body;
}
