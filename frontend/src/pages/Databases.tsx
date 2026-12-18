import { useCallback, useEffect, useMemo, type ReactNode } from 'react';
import { stopRowClick } from '@/lib/a11y'; // v0.10.455 (dış denetim D3 dilim 3); v0.10.1414 satır linki
import { SavedViewsBar } from '@/components/SavedViewsBar';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { useQuery, keepPreviousData } from '@tanstack/react-query';
import { Turtle } from 'lucide-react';
import { Topbar } from '@/components/Topbar';
import { TableSkeleton } from '@/components/Skeleton';
import { Button } from '@/components/ui/Button';
import { DependenciesTable, type DepRow } from '@/components/DependenciesTable';
import { DbColumnFilter } from './databases/DbColumnFilter';
import { depRowMatches, normalizeDepSearch } from '@/lib/depRowFilter';
import { databaseDetailHref, legacyDatabaseRowTarget } from '@/pages/databases/databaseParam';
import { useT, useLang, t as tKey, tf } from '@/lib/i18n';
import { duration } from '@/lib/format/duration'; // 2026-12-18 (Databases tur 1, D5)
import { LIVE_META } from '@/lib/autoRefresh';
import { receiverHorizonNotice, spanHorizonNotice } from '@/pages/databases/horizonNotice';
import { rowProblemSummary } from '@/pages/databases/databaseProblems';
import { api } from '@/lib/api';
import { useUrlRange, DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { encodeRange } from '@/lib/urlState';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { timeRangeToNs, rowClickHandlers } from '@/lib/utils';
import { stmtDetailHref } from '@/pages/slowqueries/stmtParam';
import { useStmtParamRedirect } from '@/pages/slowqueries/useStmtParamRedirect';
import type { SlowQueryRow } from '@/lib/types';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef, type DataTableStateProps } from '@/components/ui/DataTable';

// v0.9.874 (tutarlılık denetimi MT12) — "En pahalı ifadeler" tablosu.
// Kardeşi /slow-queries çoktan primitifte; bu tablo hem sıralanamıyordu
// hem de tanımsız `.tbl` sınıfıyla, kapsız çiziliyordu.
const DB_STMT_COLS: ColumnDef<SlowQueryRow>[] = [
  { id: 'statement', label: 'İfade',  sortValue: r => r.statement, naturalDir: 'asc', flex: true },
  { id: 'service',   label: 'Service', sortValue: r => r.service,  naturalDir: 'asc', width: 170 },
  { id: 'count',     label: 'Çağrı',  sortValue: r => r.count,     numeric: true, width: 95 },
  { id: 'p95',       label: 'P95',    sortValue: r => r.p95Ms,     numeric: true, width: 100 },
  { id: 'total',     label: 'Toplam', sortValue: r => r.totalMs,   numeric: true, width: 105 },
  { id: 'db',        label: 'DB',     sortValue: r => r.dbName || r.dbSystem, naturalDir: 'asc', width: 130 },
];
import type { DBInstance, DatabasesOverview } from '@/lib/types';
import { ListPage } from '@/components/coremetry/ListPage';
import { FIELD_SURFACE } from '@/components/coremetry/Field/fieldSurface';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { Button as ShButton } from '@/components/shadcn/button';

// /databases — two distinct panels driven by data origin:
//
//   Panel 1: "Called from services" — Dynatrace-style overview
//     of every (db_system, instance) the platform's services
//     have called. Rows derived from spans with a populated
//     db.system attribute. This is the "what depends on what"
//     view for application-side SREs.
//
//   Panel 2: "DB receiver instances" — every database
//     instance discovered via an OpenTelemetry database
//     receiver (oracledb / postgresql / mysql / redis)
//     regardless of whether the application traced it. The
//     DBA-team view: surface every monitored DB even when
//     no app-side SDK is yet in place.
//
// Splitting them prevents the two data origins (span-driven
// vs receiver-driven) from colliding in one list; each
// audience scans the panel that matches their question.
export default function DatabasesPage() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const tr = useT(); // v0.10.1525 — "All statements" / "Tüm sorgular"
  const [range, setRange] = useUrlRange(DEFAULT_RANGE_PRESET);
  // v0.9.86 (operatör talebi) — db tipi (?dbsys=) + db.name (?dbname=)
  // filtreleri. URL source-of-truth (replace:true, yabancı paramlar
  // korunur); seçenekler zaten çekilmiş satırlardan türetilir — ekstra
  // sorgu/katalog fetch'i YOK (satır sayısı sınırlı, client-side yeterli).
  const [sp, setSp] = useSearchParams();
  // v0.9.840 — SATIR-ALTI ÇEKMECE EMEKLİ. Satır tıkı artık /database
  // TAM SAYFASINA gidiyor (operatör kararı 2026-08-09, /endpoint ile
  // aynı gerekçe): çekmece caller tablosunu, bekleme/kilit şeridini,
  // motor panelini ve ifade listesini 12px dolgulu TEK bir hücreye
  // sıkıştırıyordu.
  //
  // DEĞİŞİKLİK DAR: DependenciesTable PAYLAŞILAN bir bileşen ve
  // /messaging onu satır-altı çekmecesiyle kullanmaya DEVAM ediyor.
  // Emeklilik bir prop (v0.10.1414'ten beri `rowHref`; eskiden onRowNavigate) —
  // geçen tek tüketici bu sayfa.
  const navigate = useNavigate();
  // Eski ?row= derin linkleri (saved_views satırları, postmortem'lere
  // yapıştırılmış bağlantılar) yeni sayfaya iner. Şim değil: arkasında
  // eski yüzey yok ve bu paramı artık bu sayfa YAZMIYOR. Anahtarın
  // cluster alanı doluysa o satır /messaging'e ait — dokunulmaz.
  useEffect(() => {
    const target = legacyDatabaseRowTarget(sp.toString());
    if (target) navigate(target, { replace: true });
  }, [sp, navigate]);

  const dbsys = sp.get('dbsys') ?? '';
  const dbname = sp.get('dbname') ?? '';
  // v0.10.2205 — başlık hunisi: Instance / Top callers (System / Database
  // hunileri üstteki ?dbsys / ?dbname seçicileriyle aynı durum).
  const dbinst = sp.get('dbinst') ?? '';
  const dbcaller = sp.get('dbcaller') ?? '';
  // v0.9.433 (desen paritesi, kuyruk #3a) — compare URL'de
  // (?compare=prior, Messaging v0.9.399 birebiri): copy-link ve saved
  // view compare durumunu da taşır. Opt-in — backend maliyeti ikiye katlar.
  const compare = sp.get('compare') === 'prior';
  const setCompare = (v: boolean) => setSp(prev => {
    const next = new URLSearchParams(prev);
    if (v) next.set('compare', 'prior'); else next.delete('compare');
    return next;
  }, { replace: true });
  const setFilter = (key: 'dbsys' | 'dbname' | 'dbinst' | 'dbcaller', value: string) => {
    setSp(prev => {
      const next = new URLSearchParams(prev);
      if (value) next.set(key, value); else next.delete(key);
      // Tip değişince önceki tipe ait db.name seçimi anlamsız kalır.
      if (key === 'dbsys') next.delete('dbname');
      return next;
    }, { replace: true });
  };
  // Memoize on range identity — without this, a relative range
  // resolved fresh every render reshuffles the useQuery key
  // and the table refetches on every paint.
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);


  // v0.9.763 (mockup dilim 2) — EN PAHALI İFADELER sayfanın İÇİNDE:
  // "slow queries için ayrı sayfaya gidiyorum" akışı bitiyor. Mevcut
  // dbsys/dbname filtreleri kapsamı daraltır; satır tıkı URL-first
  // ifade çekmecesini (?stmt=, v0.8.378 D2) BURADA açar. Tam katalog
  // linki duruyor. limit=10: özet görünüm; devamı katalogda.
  // 2026-12-18 (Databases tur 1, D1) — çağıran süzgeci (?dbcaller) ifadelere
  // de gider (MV ORDER BY'ında service_name önek). Instance ve env bu okumaya
  // UYGULANAMAZ (db_statement_summary_5m'de yok): kart başlığı bunu söyler.
  const stmtsQ = useQuery({
    queryKey: ['db-top-statements', from, to, dbsys, dbname, dbcaller],
    queryFn: () => api.slowQueries({
      from, to,
      db_system: dbsys || undefined, db_name: dbname || undefined,
      service: dbcaller || undefined,
      limit: 10,
    }),
    staleTime: 30_000,
  });
  const stmtDt = useDataTable<SlowQueryRow>({
    storageKey: 'databases-top-statements', columns: DB_STMT_COLS,
    rows: stmtsQ.data ?? [], initialSort: { id: 'total', dir: 'desc' },
  });
  // Tip / db.name süzgeçlerini birlikte siler — "Clear" düğmesi ve tablo
  // içi "Filtreleri temizle" AYNI URL yazımı (replace:true).
  const clearFilters = () => setSp(prev => {
    const next = new URLSearchParams(prev);
    next.delete('dbsys'); next.delete('dbname'); next.delete('dbinst'); next.delete('dbcaller');
    return next;
  }, { replace: true });
  // v0.10.954 — tablo standardı T12: ifade tablosunun yükleniyor / hata /
  // boş durumu tablonun İÇİNDE, başlık durur. dbsys/dbname sunucu isteğine
  // gidiyor: biri etkinken 0 satır "eşleşme yok" (+ Filtreleri temizle).
  // Hata eskiden hiçbir şey çizmiyordu; tablo artık her durumda durduğu
  // için boş sanılmasın diye hata satırı.
  const stmtState: Omit<DataTableStateProps<SlowQueryRow>, 'dt'> =
    stmtsQ.isPending ? { kind: 'loading', skeletonRows: 5 }
    : stmtsQ.isError ? { kind: 'error' }
    : (dbsys || dbname || dbcaller) ? { kind: 'no-match', message: 'Bu pencerede eşleşen ifade yok', onClearFilters: clearFilters }
    : { kind: 'empty', message: 'Bu pencerede eşleşen ifade yok' };

  // Eski `?stmt=` linkleri (yer imi / paylaşılmış URL) sayfaya taşınır.
  useStmtParamRedirect(range);
  // v0.9.1374 — satır tıklaması ÇEKMECE değil SAYFA açıyor
  // (operatör bildirimi: "top statements çekmece açıyor bir satır
  // üzerine basınca"). Kimlik grameri aynı: stmtDetailHref pencereyi
  // de taşır, yoksa hedef kendi sticky penceresine düşer.
  // v0.10.1414 — adres ayrı: ifade hücresi bu adrese GERÇEK <Link>; adressiz
  // (stmtHash'siz) satır açılmaz — işaret, el imleci ve link yok.
  const stmtHref = (r: SlowQueryRow): string | null =>
    r.stmtHash ? stmtDetailHref({ hash: r.stmtHash, system: r.dbSystem }, range) : null;
  // v0.9.821 — GLOBAL ENV FİLTRESİ. Bu sayfa Topbar'ın env seçimini
  // SESSİZCE YOK SAYIYORDU: operatör env=uat seçince /endpoints ve
  // /services daralıyor, /databases ise tüm ortamların veritabanlarını
  // göstermeye devam ediyordu ve hiçbir şey bunu söylemiyordu. Sessizce
  // filtrelenmemiş bir liste, filtrelenmiş gibi okunur.
  //
  // Ayrı bir sayfa-yerel select AÇILMADI: env tek bir kavram ve tek bir
  // doğruluk kaynağı olmalı (Topbar). İki seçici, iki gerçek demekti.
  const [env] = useUrlEnv();
  const lang = useLang();
  // D1 — ifade kartına uygulanamayan etkin süzgeçler (tek kısa ifade, TR/EN).
  const stmtUnapplied = [dbinst && tKey('dbStmt.f.instance', lang), env && tKey('dbStmt.f.env', lang)].filter(Boolean).join(' / ');
  const q = useQuery({
    queryKey: ['databases', from, to, compare, env],
    queryFn: () => api.databases(from, to, compare ? 'prior' : undefined, env || undefined),
    staleTime: 30_000,
    placeholderData: keepPreviousData,
  });
  const ov = q.data as DatabasesOverview | null | undefined;
  // v0.10.1027 (Databases dilim 4) — satır başına AÇIK problem işareti.
  // Anahtar STATİK: açık problem "şimdi"dir (pencereye bağlı değil) ve db
  // özneleri env'e bağlı değil — uç parametresiz. Statik anahtar global
  // keepPreviousData'nın bayat-anahtar tuzağına da düşmez (main.tsx).
  // Polling yok; yükleniyor / hata hâlinde satırlar işaretsiz çizilir — bir
  // süsleme için spinner ya da hata kutusu basılmaz. İLK okuma düşerse tablonun
  // üstünde tek nötr satır söyler (problemsLoadFailed); eski veri varken düşen
  // bir tazeleme işaretleri korur ve hiçbir şey basmaz.
  // 2026-12-18 (D7) — sayfa otomatik yenilenen rotalarda: statik anahtarlı bu
  // okuma da saatin tikinde tazelenir (LIVE_META; gizli sekmede tik yok).
  const problemsQ = useQuery({
    queryKey: ['database-problems'],
    queryFn: ({ signal }) => api.databaseProblems(signal),
    staleTime: 30_000,
    meta: LIVE_META,
  });
  const problemSubjects = problemsQ.data?.subjects;
  const problemsLoadFailed = problemsQ.isError && !problemsQ.data;

  // Split rows by origin. Span-derived rows go to the top
  // panel; receiver-discovered rows go to the bottom. Either
  // panel can be empty — we render the heading + an empty
  // state so the operator sees that we did look.
  const { spanRows, receiverRows, systems, dbNames, instances, callerNames } = useMemo(() => {
    const all = (ov?.rows ?? []) as DBInstance[];
    const sysSet = new Set<string>();
    const nameSet = new Set<string>();
    const instSet = new Set<string>();
    const callerSet = new Set<string>();
    for (const d of all) {
      if (d.system) sysSet.add(d.system);
      // db.name seçenekleri seçili tipe göre daralır (bağımlı liste).
      if (d.dbName && (!dbsys || d.system === dbsys)) nameSet.add(d.dbName);
    }
    const span: DBInstance[] = [];
    const recv: DBInstance[] = [];
    for (const d of all) {
      if (dbsys && d.system !== dbsys) continue;
      // v0.9.821 — db.name filtresi RECEIVER satırlarına UYGULANMAZ.
      // Receiver satırları metric_points'ten geliyor ve db.name TAŞIMAZ
      // (kimlikleri instance seviyesinde), yani her db.name seçimi
      // receiver panelini sessizce boşaltıyor ve "bu filtreye uyan
      // receiver yok" gibi okunuyordu — oysa doğru cümle "receiver
      // satırları bu boyutu hiç taşımaz". Panel artık FİLTRELENMEZ,
      // GİZLENİR ve sebebi yazılır (aşağıdaki render).
      if (dbname && d.source !== 'receiver' && d.dbName !== dbname) continue;
      if (d.source === 'receiver') { recv.push(d); continue; }
      // v0.10.2205 — Instance / Top callers hunileri yalnız span tablosunda.
      instSet.add(d.instance);
      for (const c of d.callers ?? []) callerSet.add(c);
      if (dbinst && d.instance !== dbinst) continue;
      if (dbcaller && !(d.callers ?? []).includes(dbcaller)) continue;
      span.push(d);
    }
    return {
      spanRows: span, receiverRows: recv,
      systems: [...sysSet].sort(), dbNames: [...nameSet].sort(),
      instances: [...instSet].filter(Boolean).sort(), callerNames: [...callerSet].sort(),
    };
  }, [ov, dbsys, dbname, dbinst, dbcaller]);

  // v0.10.18 (F0.9a) — İKİ PANELİN VERİ UFKU FARKLI ve söylenmiyordu.
  // Ufuk sayıları SUNUCUDAN geliyor: etkin saklama system_settings'ten
  // okunuyor, burada sabit yazmak operatör onu değiştirdiği an yalan
  // olurdu. Karar saf bir yardımcıda (horizonNotice.ts) ki testlenebilsin.
  //
  // ⚠ timeRangeToNs zaten memoize; windowSec de onun türevi olduğu için
  // aynı memo zincirinde kalmalı (bare hesap = her render yeni değer).
  const windowSec = useMemo(() => (to - from) / 1e9, [from, to]);
  const receiverNotice = useMemo(
    () => receiverHorizonNotice(windowSec, ov?.receiverHorizonDays, receiverRows.length),
    [windowSec, ov?.receiverHorizonDays, receiverRows.length],
  );
  const spanNotice = useMemo(
    () => (ov?.source === 'raw' ? spanHorizonNotice(windowSec, ov?.spanHorizonDays) : null),
    [windowSec, ov?.source, ov?.spanHorizonDays],
  );


  // databasePageHref — satır tıkının ve klavye Enter/o'sunun TEK
  // hedefi (v0.10.1414: DependenciesTable bu adresle satırı gerçek link
  // yapar; ayrı bir onRowNavigate sarmalayıcısı yok). Kimlik ÜÇLÜ (system, instance, dbName) ve ETİKETTEN
  // bağımsız (v0.9.821): nameOf() instance 'unknown' iken db.name'i
  // etiket olarak basıyor, onu kimlik sanmak boş bir sayfa demekti.
  // v0.10.1027 — adres ayrı bir fonksiyon: açık problem işareti (tablonun
  // `rowHref`'i) satır tıkıyla AYNI sayfaya bağlanır, ikinci bir kurulum yok.
  const databasePageHref = (r: DepRow) => databaseDetailHref({
    system: r.system,
    instance: r.instance ?? '',
    dbName: r.dbName ?? '',
    source: r.source === 'receiver' ? 'receiver' : 'spans',
  }, { range: encodeRange(range), env: env || undefined });

  // v0.10.1027 — useCallback([problemSubjects]): toRow artık problem okumasına
  // bağlı; okuma satırlardan SONRA inerse tableRows yeniden kurulur ve
  // işaretler gelir (memo yalnız spanRows'a bağlı kalsaydı gelmezdi).
  const toRow = useCallback((d: DBInstance): DepRow => {
    // Açık problem özeti; biçim farkında eşleştirme, detay kartıyla aynı aday
    // kümesinden (databaseProblems.ts dbProblemSubjectForms).
    const prob = rowProblemSummary(d, problemSubjects);
    return {
      system: d.system,
      instance: d.instance,
      dbName: d.dbName,
      spanCount: d.spanCount,
      errorCount: d.errorCount,
      errorRate: d.errorRate,
      avgDurationMs: d.avgDurationMs,
      // toRow copies EXPLICITLY — a field missing here never reaches the table,
      // however well-populated the payload is (v0.9.259's dead-P95 lesson on
      // /messaging was exactly this).
      p50DurationMs: d.p50DurationMs,
      p95DurationMs: d.p95DurationMs,
      p99DurationMs: d.p99DurationMs,
      // v0.9.433 — prior ikizi eşleşen satırların delta rozetleri
      // (DepRow bunları zaten biliyor; Messaging sözleşmesinin aynısı:
      // prior yoksa alanlar undefined kalır, rozet gizli).
      priorSpanCount: d.priorSpanCount,
      priorErrorCount: d.priorSpanCount !== undefined ? (d.priorErrorCount ?? 0) : undefined,
      priorAvgMs: d.priorAvgMs,
      priorP50Ms: d.priorP50Ms,
      priorP99Ms: d.priorP99Ms,
      callers: d.callers ?? [],
      source: d.source,
      openProblems: prob?.open,
      topSeverity: prob?.topSeverity,
    };
  }, [problemSubjects]);
  // v0.10.704 — başlık sayacı tablonun q/msys filtresini GÖRÜR: aynı saf
  // predicate (lib/depRowFilter.ts). Filtre yokken "N", varken "X / N".
  // v0.10.2205 — başlık hunileri (yalnız kimlik kolonları; sayılar yalnız sıralanır).
  const renderDbHead = (c: { id: string; label: string }): ReactNode => {
    const f = c.id === 'system' ? { v: dbsys, vals: systems, k: 'dbsys' as const }
      : c.id === 'database' ? { v: dbname, vals: dbNames, k: 'dbname' as const }
        : c.id === 'name' ? { v: dbinst, vals: instances, k: 'dbinst' as const }
          : c.id === 'callers' ? { v: dbcaller, vals: callerNames, k: 'dbcaller' as const }
            : null;
    if (!f) return c.label;
    return (
      <span className="tcf-th">
        <span className="tcf-th-l">{c.label}</span>
        <DbColumnFilter label={c.label} value={f.v} values={f.vals} onPick={v => setFilter(f.k, v)} />
      </span>
    );
  };
  const tableRows = useMemo(() => spanRows.map(toRow), [spanRows, toRow]);
  const callerTerm = normalizeDepSearch(sp.get('q'));
  const callerSystem = sp.get('msys') ?? '';
  const callerCountLabel = useMemo(() => {
    if (!callerTerm && !callerSystem) return String(tableRows.length);
    const n = tableRows.filter(r => depRowMatches(r, callerTerm, callerSystem)).length;
    return `${n} / ${tableRows.length}`;
  }, [tableRows, callerTerm, callerSystem]);

  return (
    <>
      <Topbar title={tn('nav.databases')} range={range} onRangeChange={setRange} envApplies />
      {/* Liste şablonu FAZ 4 (list-page-audit §5.1, K6): şablon üst süzgeç satırını ve ana tabloyu
          sarar; receiver ve ifade tabloları gövdede aynen. Şeritteki arama (?q / ?msys) tablonun
          kendi şeridinde kalır, ?dbsys / ?dbname ile birleşmez. Sağ uç boş (K2). */}
      <ListPage
        search={(
          <NativeSelect size="sm" className={FIELD_SURFACE} value={dbsys}
            onChange={e => setFilter('dbsys', e.target.value)}
            title="db.system'e göre filtrele">
            <NativeSelectOption value="">All types</NativeSelectOption>
            {systems.map(x => <NativeSelectOption key={x} value={x}>{x}</NativeSelectOption>)}
          </NativeSelect>
        )}
        filtersActive={dbname ? 1 : 0}
        filters={(
          <NativeSelect size="sm" className={FIELD_SURFACE} value={dbname}
            onChange={e => setFilter('dbname', e.target.value)}
            title="db.name'e göre filtrele">
            <NativeSelectOption value="">All db names</NativeSelectOption>
            {dbNames.map(x => <NativeSelectOption key={x} value={x}>{x}</NativeSelectOption>)}
          </NativeSelect>
        )}
        // v0.9.405 — URL-state taşıyan sayfa görünüm kaydedebilmeli (saved_views, Endpoints emsali).
        saved={<SavedViewsBar page="databases" variant="compact" />}
        // Clear yalnız süzgeç etkinken (K10: q / msys / compare'i korur, aynen).
        actions={(
          <>
            {(dbsys || dbname || dbinst || dbcaller) && (
              <Button variant="secondary" onClick={clearFilters}>Clear</Button>
            )}
            <Link to="/databases/slow-queries" className="sec"
              title="Every statement class across services, sorted by total DB time (server-side, all pages)">
              <Turtle size={14} strokeWidth={1.75} /> {tr('stmt.allStatements')} →
            </Link>
          </>
        )}
        // K3: kıyas görünüm seçeneği, tablo üstü sağ. v0.9.433 — Messaging'in kıyasının birebiri;
        // v0.10.1025 (R1) — prior aynı sayıda 5 dk kova, süren pencerede dolu kısma oranlanır.
        viewOptions={(
          <ShButton variant="secondary" size="xs" aria-pressed={compare}
            title="Bu pencereyi bir önceki pencereyle karşılaştırır. Süren pencerede önceki pencerenin sayıları (çağrı, hata), süren pencerenin dolu kısmına oranlanır. İkinci bir sunucu okuması ekler; varsayılan kapalı."
            onClick={() => setCompare(!compare)}>
            Compare vs prior
          </ShButton>
        )}>
        {/* v0.9.834 — v0.9.820'nin KPI şeridi + üç grafiği ve v0.9.822'nin
            doygunluk karosu KALDIRILDI (operatör: bu metrikler gereksiz).
            Doygunluk VERİSİ kaybolmadı: receiver satırının çekmecesinde
            (oturumlar, wait class'ları, tablespace) yaşamaya devam
            ediyor — giden yalnız karo ve karodan çekmeceye giden tık
            kısayolu. /api/databases/series ile /api/databases/saturation
            uçları ve okuyucuları da silindi. */}
        {/* v0.9.821 — DÜRÜSTLÜK ŞERİTLERİ. Üçü de yalnız gerçekten
            geçerliyken çıkar; her sayfada duran bir uyarı, hiçbir sayfada
            okunmayan bir uyarıdır. */}
        {ov?.source === 'raw' && (
          <HonestyStrip tone="var(--accent)">
            Kaynak: <b>ham spans</b> — <code>env={env}</code> filtresi
            db_summary_5m rollup&#39;ında olmayan bir boyut, okuma ham
            span&#39;lere düşüyor. Sayılar rollup yolununkiyle birebir aynı
            OLMAYABİLİR (quantile&#39;lar burada ham span&#39;lerden hesaplanıyor)
            ve bu okuma prod ölçeğinde belirgin biçimde daha pahalı.
            {ov?.receiversSkipped === 'env' && <> Receiver paneli bu modda
            {' '}<b>doldurulmuyor</b>: metric_points <code>deploy_env</code>
            {' '}taşımıyor, yani receiver satırları env&#39;e göre daraltılamaz
            ve daraltılmamış satırları daraltılmış bir listenin yanına
            koymak aynı yalan olurdu.</>}
          </HonestyStrip>
        )}
        {ov?.rowsCapped && (
          <HonestyStrip tone="var(--warn)">
            Satır okuması <b>{ov.rowLimit?.toLocaleString()}</b> tavanına
            dayandı — liste EKSİK olabilir. Tip / db.name filtresiyle
            daraltın; aşağıdaki panel sayıları yalnız dönen satırları
            anlatır.
          </HonestyStrip>
        )}
        {ov?.receiversCapped && (
          <HonestyStrip tone="var(--warn)">
            Receiver keşfi motor başına{' '}
            <b>{ov.receiverLimit?.toLocaleString()}</b> instance tavanına
            dayandı — en az veri yayanlar listeden düşmüş olabilir
            (sıralama datapoint hacmine göre, alfabetik değil).
          </HonestyStrip>
        )}
        {/* v0.10.18 (F0.9a) — UFUK BEYANLARI. İki panel farklı saklamadan
            okuyor ve bu hiçbir yerde söylenmiyordu; operatör ?range=30d
            seçtiğinde üstteki dolu, alttaki boş çıkıyor ve nedenini
            okumuyordu. Şerit yalnız pencere ufku GERÇEKTEN aştığında
            çıkar — her zaman duran bir uyarı okunmayan bir uyarıdır. */}
        {spanNotice && (
          <HonestyStrip tone="var(--warn)">
            {spanNotice.text}
          </HonestyStrip>
        )}
        {receiverNotice?.kind === 'declares-limit' && (
          <HonestyStrip tone="var(--warn)">
            {receiverNotice.text}
          </HonestyStrip>
        )}
        {q.isPending && <TableSkeleton rows={8} cols={11} wideFirst />}
        {q.isError && (
          <div style={{ color: 'var(--err)', fontSize: 12 }}>
            Failed to load databases overview.
          </div>
        )}
        {ov && (
          <>
            <SectionHeader
              title={`Called from services (${callerCountLabel})`}
              subtitle={`Derived from spans with a populated `}
              code="db.system"
              tail=" attribute. Satır tıkı veritabanı detay SAYFASINI açar." />
            {/* v0.10.954 — tablo standardı T12: boş / eşleşme yok paylaşılan
                tablonun İÇİNDE (DependenciesTable `state`), başlık durur. Tip /
                db.name süzgeci satırları elediyse "eşleşme yok" + Clear'ın aynısı. */}
            {/* v0.10.1025 — compare GEÇİYOR. v0.9.433'ten beri "Compare vs
                prior" kutusu sunucudan prior'u çekiyor, toRow prior*'ı
                satıra kopyalıyordu ama bu mount `compare` geçmiyordu ve
                DependenciesTable'ın her delta rozeti `compare &&` kapılı:
                kutu ÖLÜYDÜ (Messaging.tsx geçiyordu). Pin:
                databases/compareWiring.pin.test.ts. */}
            {/* v0.10.1027 — işaret kümesi eksik olabilir: sunucu taraması
                tavana dayandı. Yalnız o zaman çıkar; sessizce eksik bir
                küme "bu veritabanında problem yok" diye okunurdu. */}
            {problemsQ.data?.truncated && (
              <HonestyStrip tone="var(--warn)">
                Problem işaretleri eksik olabilir — açık veritabanı problemi sayısı tarama tavanını aştı.
              </HonestyStrip>
            )}
            {/* İşaretsiz satırlar "problem yok" diye okunmasın — ama bir süsleme
                için hata kutusu da basılmaz, liste engellenmez. */}
            {problemsLoadFailed && (
              <div className="dep-prob-note">Problem işaretleri yüklenemedi.</div>
            )}
            <DependenciesTable rows={tableRows} kind="db" range={range} compare={compare}
              rowHref={databasePageHref}
              reorderable renderHeadLabel={renderDbHead}
              state={dbsys || dbname || dbinst || dbcaller
                ? { kind: 'no-match', onClearFilters: clearFilters }
                : { kind: 'empty', message: "Bu pencerede servislerin yaydığı veritabanı span'i yok — bu bölümün dolması için uygulama servislerinden birine bir OTel SDK bağla." }} />

            <div style={{ height: 24 }} />

            {/* v0.9.821 — db.name filtresi altında bu panel GİZLENİR.
                Receiver satırları metric_points'ten geliyor ve db.name
                TAŞIMAZ; filtre uygulandığında panel sessizce boşalıyor ve
                "bu filtreye uyan receiver yok" diye okunuyordu. Doğru
                cümle "receiver satırları bu boyutu hiç taşımaz" ve bunu
                boş bir tablo söyleyemez. */}
            {dbname ? (
              <>
                <SectionHeader
                  title="DB receiver instances (gizli)"
                  subtitle="Receiver satırları "
                  code="db.name"
                  tail=" taşımaz — kimlikleri instance seviyesindedir (metric_points'te böyle bir boyut yok)." />
                <EmptyHint>
                  <b>db.name = {dbname}</b> filtresi açıkken bu panel gizleniyor.
                  Filtreyi uygulasaydık panel boşalır ve &quot;bu veritabanına ait
                  receiver yok&quot; gibi okunurdu; oysa receiver satırları o
                  boyutu hiç taşımıyor. Filtreyi temizleyin ({receiverRows.length}
                  {' '}instance bekliyor).
                </EmptyHint>
              </>
            ) : (
              <>
                <SectionHeader
                  title={`DB receiver instances (${receiverRows.length})`}
                  subtitle="OpenTelemetry database-receiver instances — discovered from "
                  code="oracledb.* / postgresql.* / mysql.* / redis.*"
                  tail=" metric_points. Satır tıkı detay sayfasını açar; motor paneli (oturumlar, wait class'ları, buffer pool, keyspace'ler…) orada." />
                {/* v0.10.954 — tablo standardı T12: env kapısı ("SORULMADI") tablonun
                    DIŞINDA kalır — sorgu hiç atılmadı, tablo anlamsız. Diğer boş
                    hâller paylaşılan tablonun İÇİNDE (DependenciesTable `state`). */}
                {/* v0.10.1025 — bu mount `compare` BİLEREK geçmiyor: receiver
                    satırları metric_points'ten keşfediliyor, RED'leri tanım
                    gereği SIFIR ve prior okuması (GetDatabasesRollup) receiver
                    keşfini hiç yapmıyor — kimlikleri de db.name taşımaz (''),
                    MV satırlarınınki ise 'default'a çözülür, yani mergeDBPrior
                    bunlara prior yazmaz. Geçseydi de hiçbir rozet çizilmezdi;
                    geçmemek, burada kıyas OLMADIĞINI koda yazıyor (pin:
                    databases/compareWiring.pin.test.ts). */}
                {receiverRows.length === 0 && ov?.receiversSkipped === 'env' ? (
                  <EmptyHint>
                    {`env=${env} filtresi açıkken receiver keşfi hiç çalışmıyor (metric_points deploy_env taşımıyor) — bu panel "boş" değil, SORULMADI.`}
                  </EmptyHint>
                ) : (
                  <DependenciesTable rows={receiverRows.map(toRow)} kind="db" range={range}
                    storageKey="deps-db-receivers"
                    rowHref={databasePageHref}
                    state={dbsys
                      ? { kind: 'no-match', onClearFilters: clearFilters }
                      /* v0.10.18 (F0.9a) — SIRA ÖNEMLİ. Pencere saklama
                         ufkunu aşıyorsa boş panelin sebebi kurulum DEĞİL,
                         TTL. Eski metin ("receiver kur") o durumda yanlış
                         teşhis veriyor ve operatörü var olmayan bir kurulum
                         sorununu kovalamaya gönderiyordu. */
                      : receiverNotice?.kind === 'explains-empty'
                        ? { kind: 'empty', message: receiverNotice.text }
                        : { kind: 'empty', message: "Bu pencerede receiver'ın keşfettiği instance yok — veritabanlarından birine bir OpenTelemetry veritabanı receiver'ı (oracledb / postgresql / mysql / redis) yönelt; keşfedilen instance burada görünür." }} />
                )}
              </>
            )}

            {/* v0.9.763 (mockup dilim 2) — EN PAHALI İFADELER sayfanın
                içinde; dbsys/dbname filtreleri kapsamı daraltır, satır
                tıkı ifade çekmecesini burada açar. Tam katalog linki
                üstte duruyor. */}
            <div style={{ marginTop: 18 }}>
              <SectionHeader
                title={`En pahalı ifadeler${dbname ? ` · ${dbname}` : dbsys ? ` · ${dbsys}` : ''} (ilk 10)`}
                subtitle="Toplam süreye göre; satır tıkı ifade detayını açar ("
                code="?stmt="
                tail={` derin-linklenebilir). Tam katalog: ${tr('stmt.allStatements')} →`}
                note={stmtUnapplied ? tf('dbStmt.notApplied', lang, { f: stmtUnapplied }) : undefined} />
              {/* v0.9.874 (tutarlılık denetimi MT12) — ÖNCE KAP, SONRA
                  PRİMİTİF. Bu tablo `.tbl` sınıfıyla çiziliyordu; o sınıf
                  globals.css'te TANIMSIZ (ölü sınıf, okuyanı yanıltıyordu)
                  ve `.table-wrap` kabı da YOKTU. Sabit düzen + kap yokluğu
                  = dar ekranda sayfanın yatay taşması (v0.9.640 sızıntısı). */}
              <div className="table-wrap">
                <table {...stmtDt.tableProps}>
                  <DataTableColgroup dt={stmtDt} />
                  <DataTableHead dt={stmtDt} />
                  <tbody>
                    {stmtDt.sortedRows.length === 0 ? <DataTableState dt={stmtDt} {...stmtState} /> : stmtDt.sortedRows.map((r, i) => {
                      /* v0.10.933 (tablo standardı T2) — stmtHash'siz satır açılmaz:
                         işaret (el imleci + hover) yalnız açılan satıra; satır içi
                         koşullu cursor kalktı.
                         v0.10.943 (T7) — tam ifade ipucu satırdan ifade hücresine;
                         maxWidth sabit düzende etkisizdi (genişlik colgroup'ta).
                         v0.10.1414 — açılan satır gerçek link (rowActivation → rowClickHandlers). */
                      const href = stmtHref(r);
                      return (
                      <tr key={r.stmtHash ?? i}
                        {...(href ? rowClickHandlers(href, () => navigate(href)) : {})}>
                        <td className="mono" title={r.sampleStatement || r.statement}>
                          {href
                            ? <Link to={href} onClick={stopRowClick} className="cell-link cell-link--block">{r.statement}</Link>
                            : r.statement}
                        </td>
                        <td>{r.service}</td>
                        <DataTableCell dt={stmtDt} col="count" row={r} value={r.count} />
                        <DataTableCell dt={stmtDt} col="p95" row={r} value={duration(r.p95Ms, lang)} />
                        <DataTableCell dt={stmtDt} col="total" row={r}><b>{duration(r.totalMs, lang)}</b></DataTableCell>
                        {/* v0.9.821 — ÇOK-DB BELİRSİZLİK İŞARETİ geri
                            geldi. SlowQueries sayfası bunu v0.9.272'den
                            beri çiziyordu ama bu KARDEŞ tablo yalnız adı
                            basıyordu: aynı ifadenin pencerede birden çok
                            veritabanına gittiği durumda burada tek bir ad
                            görünüyor ve o veritabanına aitmiş gibi
                            okunuyordu. Gruplama db_name'i katlıyor, yani
                            gösterilen ad onlardan BİRİ. */}
                        <td className="num">
                          {r.dbName
                            ? <>
                                {r.dbName}
                                {r.dbNameCount > 1 && (
                                  <span style={{ color: 'var(--text3)', marginLeft: 4 }}
                                    title={`Bu ifade pencerede ${r.dbNameCount} farklı veritabanına gitti; gösterilen onlardan biri.`}>
                                    +{r.dbNameCount - 1}
                                  </span>
                                )}
                              </>
                            : r.dbSystem}
                        </td>
                      </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            </div>
          </>
        )}
      </ListPage>
    </>
  );
}

function SectionHeader({ title, subtitle, code, tail, note }: {
  title: string;
  subtitle: string;
  code: string;
  tail: string;
  /** 2026-12-18 (D1) — uygulanmayan süzgeç beyanı; başlık satırında soluk. */
  note?: string;
}) {
  return (
    <>
      <div style={{
        fontSize: 13, fontWeight: 700, marginBottom: 4,
        color: 'var(--text)',
      }}>{title}{note && <span data-testid="stmt-unapplied" style={{ marginLeft: 8, fontSize: 11.5, fontWeight: 400, color: 'var(--text3)' }}>· {note}</span>}</div>
      <div style={{ marginBottom: 12, fontSize: 12, color: 'var(--text2)' }}>
        {subtitle}<code>{code}</code>{tail}
      </div>
    </>
  );
}

// HonestyStrip — kaynak / tavan şeritlerinin tek görsel dili
// (v0.9.821). Endpoints'in havuz şeridiyle aynı anatomi: sol kenarda
// renkli çubuk, yumuşak zemin, tek paragraf.
function HonestyStrip({ tone, children }: { tone: string; children: React.ReactNode }) {
  return (
    <div style={{
      padding: '8px 12px', marginBottom: 10, fontSize: 11.5,
      border: '1px solid var(--border)', borderLeft: `3px solid ${tone}`,
      borderRadius: 6, background: 'var(--bg2)', color: 'var(--text2)',
      lineHeight: 1.5,
    }}>{children}</div>
  );
}

function EmptyHint({ children }: { children: React.ReactNode }) {
  return (
    <div style={{
      padding: 14, borderRadius: 6, marginBottom: 8,
      background: 'var(--bg2)', border: '1px dashed var(--border)',
      fontSize: 12, color: 'var(--text3)',
    }}>{children}</div>
  );
}
