import { useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { Button } from '@/components/ui/Button';
import { SegmentedControl } from '@/components/ui'; // v0.10.914 dilim 2 (buton bütünlüğü)
import { IconSparkles } from '@/components/icons';
import { useDataTable, DataTableColgroup, DataTableHead, DataTableState, type ColumnDef } from '@/components/ui/DataTable';
import { api } from '@/lib/api';
import { tsLong, fmtFixed, fmtPct } from '@/lib/utils';
import { serviceHref, eventLifespanWindow, exceptionGroupWindow } from '@/lib/serviceHref';
import { SHIFT_WINDOWS, normalizeShiftWindow, shiftWindowNs } from './shift/shiftWindow';
import type { Problem, ChangedService, ExceptionGroup } from '@/lib/types';
import { PageShell } from '@/components/coremetry/PageShell';
import { RenderedMarkdown } from '@/components/Markdown';
import { useT } from '@/lib/i18n';
import { AiGeneratedMark } from '@/components/ai/AiGeneratedMark'; // wave 3 — AI içeriği etiketi
import { EntityLink } from '@/components/coremetry/entity/EntityLink';

// Shift.tsx — /shift vardiya özeti (v0.9.1072, Faz 3.2; mockup
// operatör-onaylı). Vardiya devri bugüne dek 4 sayfa gezilerek
// yapılıyordu; burada üç tablo + tek ✨: pencerede açılan/çözülen
// problemler, en çok kötüleşen servisler, pencerede doğan exception
// imzaları. Liste-üstü KPI/grafik bloğu BİLİNÇLİ yok (v0.9.834-835
// operatör kararı — tablo+yoğunluk dili).
//
// Pencere ?w= URL'de (rung'lu — sunucu tek otorite; SavedViewsBar yok,
// paylaşılabilir link yeter). AI anlatımı inline panelde (SlowQueries
// emsali) — tek-atış sonuç, çekmece sohbeti değil.

const PROBLEM_COLS: ColumnDef<Problem>[] = [
  { id: 'prio', label: 'Öncelik', sortValue: p => p.priority ?? 'P9', width: 80 },
  { id: 'service', label: 'Servis', sortValue: p => p.service, width: 180 },
  { id: 'rule', label: 'Kural', sortValue: p => p.ruleName, width: 240 },
  { id: 'opened', label: 'Açıldı', sortValue: p => p.startedAt, numeric: true, width: 150 },
  { id: 'state', label: 'Durum', sortValue: p => (p.resolvedAt ? 1 : 0), width: 140 },
  { id: 'rc', label: 'Kök neden', sortValue: p => p.rootCause?.topSuspect ?? '', width: 220 },
];

const WORSE_COLS: ColumnDef<ChangedService>[] = [
  { id: 'service', label: 'Servis', sortValue: c => c.service, width: 200 },
  { id: 'err', label: 'Hata oranı', sortValue: c => c.errDeltaPct, numeric: true, width: 190 },
  { id: 'p99', label: 'P99', sortValue: c => c.p99DeltaPct, numeric: true, width: 220 },
  { id: 'rate', label: 'Rate', sortValue: c => c.rateDeltaPct, numeric: true, width: 170 },
  { id: 'score', label: 'Skor', sortValue: c => c.score, numeric: true, width: 80 },
];

const EXC_COLS: ColumnDef<ExceptionGroup>[] = [
  { id: 'type', label: 'Tip', sortValue: g => g.type, width: 320 },
  { id: 'service', label: 'Servis', sortValue: g => g.service, width: 180 },
  { id: 'first', label: 'İlk görülme', sortValue: g => g.firstSeen, numeric: true, width: 150 },
  { id: 'occ', label: 'Adet', sortValue: g => g.occurrences, numeric: true, width: 90 },
];

export default function ShiftPage() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const [searchParams, setSearchParams] = useSearchParams();
  const w = normalizeShiftWindow(searchParams.get('w'));
  const setW = (next: string) => {
    setSearchParams(prev => {
      const p = new URLSearchParams(prev);
      if (next === '12h') p.delete('w'); else p.set('w', next);
      return p;
    }, { replace: true });
  };

  const q = useQuery({
    queryKey: ['shift', w],
    queryFn: () => api.shiftSummary(w),
    staleTime: 55_000, // sunucu cache TTL'i 60s — çift fetch yok
  });

  // ✨ tek-atış anlatım — inline panel (SlowQueries emsali). Fetch yalnız
  // tıkla (ES/LLM maliyet disiplini: hiçbir şey önceden istenmez).
  const [ai, setAi] = useState<{ busy: boolean; text: string | null; err: string | null }>({ busy: false, text: null, err: null });
  const explain = async () => {
    setAi({ busy: true, text: null, err: null });
    try {
      const r = await api.explainShift(w);
      setAi({ busy: false, text: r.explanation, err: null });
    } catch (e) {
      setAi({ busy: false, text: null, err: e instanceof Error ? e.message : 'Anlatım alınamadı' });
    }
  };

  const problems = useMemo(() => q.data?.problems ?? [], [q.data]);
  const worsened = useMemo(() => q.data?.worsened ?? [], [q.data]);
  // v0.10.1090 — sunucu yöne göre gruplar (shiftChangeGroups): iyileşen
  // servis artık "kötüleşen" başlığı altında değil.
  const lost = useMemo(() => q.data?.lost ?? [], [q.data]);
  const improved = useMemo(() => q.data?.improved ?? [], [q.data]);
  const excs = useMemo(() => q.data?.newExceptions ?? [], [q.data]);

  // v0.9.1322 (§3.1 K3) — "en çok kötüleşen" satırının kendi zaman damgası
  // YOK (ChangedService iki pencerenin kıyası), dürüst penceresi sayfanın
  // baktığı aralık. Date.now() render'da çağrılmaz — useMemo veri her
  // tazelendiğinde (dataUpdatedAt) yeniden hesaplar; çıplak bir now()
  // her render'da yeni href üretirdi (v0.5.184 sınıfının akrabası).
  const pageWindow = useMemo(() => shiftWindowNs(w), [w, q.dataUpdatedAt]);

  const probT = useDataTable({ rows: problems, columns: PROBLEM_COLS, storageKey: 'shift-problems', initialSort: { id: 'opened', dir: 'desc' } });
  const worseT = useDataTable({ rows: worsened, columns: WORSE_COLS, storageKey: 'shift-worsened', initialSort: { id: 'score', dir: 'desc' } });
  const lostT = useDataTable({ rows: lost, columns: WORSE_COLS, storageKey: 'shift-lost', initialSort: { id: 'score', dir: 'desc' } });
  const betterT = useDataTable({ rows: improved, columns: WORSE_COLS, storageKey: 'shift-improved', initialSort: { id: 'score', dir: 'desc' } });
  const excT = useDataTable({ rows: excs, columns: EXC_COLS, storageKey: 'shift-exceptions', initialSort: { id: 'occ', dir: 'desc' } });

  return (
    <>
    <Topbar title={tn('nav.shift')} />
    <PageShell>
      <div style={{ display: 'flex', alignItems: 'center', gap: 10, margin: '10px 0 16px' }}>
        <SegmentedControl size="sm" aria-label="Vardiya penceresi" value={w} onChange={setW}
          options={SHIFT_WINDOWS.map(win => ({ value: win, label: `Son ${win}` }))} />
        <Button variant="secondary" size="sm" onClick={explain} disabled={ai.busy}
          title="Bu pencerenin hazır kanıt paketini AI anlatır">
          <IconSparkles /> Vardiyayı anlat
        </Button>
      </div>

      {/* Faz 0.5 — model markdown üretiyor; burası ham basıyordu, yani
          "kalın" işaretleri ekranda yıldızlarıyla görünüyordu: v0.9.641'in
          CopilotExplain'de düzelttiği kusurun aynısı, üç yüzey daha.
          pre-wrap KALKTI — RenderedMarkdown kendi p/ul bloklarını kuruyor,
          ikisi birlikte satır aralarını ikiye katlıyor. */}
      {(ai.busy || ai.text || ai.err) && (
        <div style={{
          padding: '12px 14px', marginBottom: 16, borderRadius: 6,
          background: 'var(--bg2)', border: '1px solid var(--border)',
          fontSize: 12.5, lineHeight: 1.55,
        }}>
          <div style={{ fontSize: 10.5, fontWeight: 700, letterSpacing: 0.4, color: 'var(--text2)', marginBottom: 6 }}>
            AI VARDİYA ANLATIMI {ai.text && <AiGeneratedMark style={{ marginLeft: 6 }} />}
          </div>
          {ai.busy && <Spinner />}
          {ai.err && <span style={{ color: 'var(--err)' }}>{ai.err}</span>}
          {ai.text && <RenderedMarkdown text={ai.text} />}
        </div>
      )}

      {q.isPending && <Spinner />}
      {q.isError && (
        <Empty icon="✗" title="Vardiya özeti yüklenemedi">
          /api/shift isteği hata verdi — sunucu logunu kontrol edin.
        </Empty>
      )}
      {q.data && (
        <>
          <Section title={`Pencerede açılan problemler (${q.data.problemsTotal})`}
            sub={q.data.problemsTotal > problems.length
              ? `en yeni ${problems.length} gösteriliyor — kapananlar soluk`
              : 'kapananlar soluk — gece ne oldu, ne kendi kendine düzeldi'}>
            {/* v0.10.954 — tablo standardı T12: üç bölümün boş hâli tablonun
                İÇİNDE, başlık durur (özet düzeyi yükleniyor / hata yukarıda). */}
            <table {...probT.tableProps}>
              <DataTableColgroup dt={probT} />
              <DataTableHead dt={probT} />
              <tbody>
                {problems.length === 0 ? <DataTableState dt={probT} kind="empty" message="Pencerede problem açılmadı — sakin bir vardiya." /> : probT.sortedRows.map((p: Problem) => (
                  <tr key={p.id} style={p.resolvedAt ? { opacity: 0.45 } : undefined}>
                    <td>{p.priority && <span className={`badge ${p.priority === 'P1' ? 'b-err' : p.priority === 'P2' ? 'b-warn' : 'b-info'}`}>{p.priority}</span>}</td>
                    <td><EntityLink to={{ kind: 'subject', service: p.service, subjectKind: p.kind, opts: { range: eventLifespanWindow(p) } }} /></td>
                    <td><Link to={`/problems?problem=${encodeURIComponent(p.id)}`}>{p.ruleName}</Link></td>
                    <td className="mono">{tsLong(p.startedAt)}</td>
                    <td>{p.resolvedAt ? `kapandı ${tsLong(p.resolvedAt)}` : p.status}</td>
                    <td title={p.rootCause?.topSuspect ?? ''}>
                      {p.rootCause?.topSuspect
                        ? `${p.rootCause.topSuspect} (%${Math.round((p.rootCause.confidence ?? 0) * 100)})`
                        : p.recentDeploy ? `deploy${p.recentDeploy.version ? ` ${p.recentDeploy.version}` : ''}` : '—'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Section>

          <Section title="En çok kötüleşen servisler"
            sub="pencere vs önceki eş-boy pencere (MV kıyası)">
            <table {...worseT.tableProps}>
              <DataTableColgroup dt={worseT} />
              <DataTableHead dt={worseT} />
              <tbody>
                {worsened.length === 0 ? <DataTableState dt={worseT} kind="empty" message="Kayda değer kötüleşme yok — önceki pencereye göre kötüleşen servis bulunmadı." /> : worseT.sortedRows.map((c: ChangedService) => changeRow(c, pageWindow))}
              </tbody>
            </table>
          </Section>

          <Section title="Trafiği kesilen servisler"
            sub="trafik ≥ %90 düştü — ne iyileşme ne kötüleşme, ayrı bir olay">
            <table {...lostT.tableProps}>
              <DataTableColgroup dt={lostT} />
              <DataTableHead dt={lostT} />
              <tbody>
                {lost.length === 0 ? <DataTableState dt={lostT} kind="empty" message="Trafiği kesilen servis yok." /> : lostT.sortedRows.map((c: ChangedService) => changeRow(c, pageWindow))}
              </tbody>
            </table>
          </Section>

          <Section title="İyileşen servisler"
            sub="hata / p99 düştü ya da yalnız trafik azaldı">
            <table {...betterT.tableProps}>
              <DataTableColgroup dt={betterT} />
              <DataTableHead dt={betterT} />
              <tbody>
                {improved.length === 0 ? <DataTableState dt={betterT} kind="empty" message="İyileşen servis yok." /> : betterT.sortedRows.map((c: ChangedService) => changeRow(c, pageWindow))}
              </tbody>
            </table>
          </Section>

          <Section title={`Yeni exception imzaları (${q.data.newExceptionsTotal})`}
            sub={q.data.newExceptionsTotal > excs.length
              ? `ilk görülme bu pencerede — en yoğun ${excs.length} gösteriliyor`
              : 'ilk görülme bu pencerede'}>
            <table {...excT.tableProps}>
              <DataTableColgroup dt={excT} />
              <DataTableHead dt={excT} />
              <tbody>
                {excs.length === 0 ? <DataTableState dt={excT} kind="empty" message="Yeni imza yok — bu pencerede ilk kez görülen exception grubu bulunmadı." /> : excT.sortedRows.map((g: ExceptionGroup) => (
                  <tr key={g.fingerprint}>
                    <td className="mono" title={g.type}>
                      <Link to={`/problems?exc=${encodeURIComponent(g.fingerprint)}`}>{g.type}</Link>
                    </td>
                    <td><EntityLink to={{ kind: 'service', name: g.service, opts: { range: exceptionGroupWindow(g) } }}>{g.service}</EntityLink></td>
                    <td className="mono">{tsLong(g.firstSeen)}</td>
                    <td className="num">{g.occurrences}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Section>
        </>
      )}
    </PageShell>
    </>
  );
}

function Section({ title, sub, children }: { title: string; sub?: string; children: React.ReactNode }) {
  return (
    <div style={{ marginBottom: 22 }}>
      <div style={{ display: 'flex', alignItems: 'baseline', gap: 8, marginBottom: 8 }}>
        <span style={{ fontSize: 11, fontWeight: 700, letterSpacing: 0.4, textTransform: 'uppercase', color: 'var(--text2)' }}>{title}</span>
        {sub && <span style={{ fontSize: 10.5, color: 'var(--text3)' }}>{sub}</span>}
      </div>
      {children}
    </div>
  );
}

// changeRow — üç değişim tablosunun (kötüleşen / trafiği kesilen /
// iyileşen) ortak satırı; sütunlar WORSE_COLS.
function changeRow(c: ChangedService, pageWindow: { fromNs: number; toNs: number }) {
  return (
    <tr key={c.service}>
      <td><EntityLink to={{ kind: 'service', name: c.service, opts: { range: pageWindow } }}>{c.service}</EntityLink></td>
      <td className="num">{deltaCell(c.baselineErrorRate * 100, c.currentErrorRate * 100, '%', c.errDeltaPct)}</td>
      <td className="num">{deltaCell(c.baselineP99Ms, c.currentP99Ms, 'ms', c.p99DeltaPct)}</td>
      <td className="num">{deltaCell(c.baselineRate, c.currentRate, '/s', c.rateDeltaPct)}</td>
      <td className="num">{fmtFixed(c.score, 1)}</td>
    </tr>
  );
}

function deltaCell(base: number, cur: number, unit: string, deltaPct: number) {
  if (base === 0 && cur === 0) return <span style={{ color: 'var(--text3)' }}>—</span>;
  // v0.10.929 (K5) — iyileşme nötr (--text2), kötüleşme kırmızı kalır;
  // eşit değer (cur === base) nötr ve ok işaretsiz (eskiden yeşil '↓').
  const worse = cur > base;
  const arrow = cur > base ? ' ↑' : cur < base ? ' ↓' : '';
  return (
    <span style={{ color: worse ? 'var(--err)' : 'var(--text2)' }}>
      {fmtFixed(base, 1)}{unit} → {fmtFixed(cur, 1)}{unit} ({deltaPct > 0 ? '+' : ''}{fmtPct(deltaPct, 0)}){arrow}
    </span>
  );
}
