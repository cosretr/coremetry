import { useCallback, useEffect, useMemo, type ReactNode } from 'react';
import { stopRowClick } from '@/lib/a11y'; // v0.10.455 (dış denetim D3 dilim 3); v0.10.1414 satır linki
import { SavedViewsBar } from '@/components/SavedViewsBar';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { useQuery, keepPreviousData } from '@tanstack/react-query';
import { Turtle } from 'lucide-react';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { Input } from '@/components/shadcn/input';
import type { Lang } from '@/lib/i18n';
import { Topbar } from '@/components/Topbar';
import { QueryError } from '@/components/QueryError';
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
import { timeRangeToNs, rowClickHandlers, fmtNum } from '@/lib/utils';
import { compact } from '@/lib/format/number';
import { stmtDetailHref } from '@/pages/slowqueries/stmtParam';
import { useStmtParamRedirect } from '@/pages/slowqueries/useStmtParamRedirect';
import type { SlowQueryRow } from '@/lib/types';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef, type DataTableStateProps } from '@/components/ui/DataTable';

// v0.9.874 (tutarlılık denetimi MT12) — "En pahalı ifadeler" tablosu.
// Kardeşi /slow-queries çoktan primitifte; bu tablo hem sıralanamıyordu
// hem de tanımsız `.tbl` sınıfıyla, kapsız çiziliyordu.
// 2026-12-18 (Databases tur 2, madde 7) — başlıklar katalogdan (eskiden
// TR + EN karışık sabit metin).
const dbStmtCols = (lang: Lang): ColumnDef<SlowQueryRow>[] => [
  { id: 'statement', label: tKey('dbList.stmt.col.statement', lang), sortValue: r => r.statement, naturalDir: 'asc', flex: true },
  { id: 'service',   label: tKey('dbList.stmt.col.service', lang),   sortValue: r => r.service,  naturalDir: 'asc', width: 170 },
  { id: 'count',     label: tKey('dbList.stmt.col.calls', lang),     sortValue: r => r.count,     numeric: true, width: 95 },
  { id: 'p95',       label: 'P95',    sortValue: r => r.p95Ms,     numeric: true, width: 100 },
  { id: 'total',     label: tKey('dbList.stmt.col.total', lang),     sortValue: r => r.totalMs,   numeric: true, width: 105 },
  { id: 'db',        label: 'DB',     sortValue: r => r.dbName || r.dbSystem, naturalDir: 'asc', width: 130 },
];
import type { DBInstance, DatabasesOverview } from '@/lib/types';
import { ListPage } from '@/components/coremetry/ListPage';
import { FIELD_SURFACE } from '@/components/coremetry/Field/fieldSurface';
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

  // 2026-12-18 (Databases tur 2, madde 3) — tablonun eski şerit System
  // seçicisi (?msys) kalktı; System süzgeci TEK: başlık hunisi (?dbsys). Eski
  // ?msys bağlantıları (kayıtlı görünüm, paylaşılmış URL) ?dbsys'e çevrilir —
  // ikisi de aynı süzgeç (iki tabloda db.system eşitliği). Her ikisi varsa
  // ?dbsys kazanır, msys yalnız silinir.
  useEffect(() => {
    const msys = sp.get('msys');
    if (msys === null) return;
    setSp(prev => {
      const next = new URLSearchParams(prev);
      if (msys && !next.get('dbsys')) next.set('dbsys', msys);
      next.delete('msys');
      return next;
    }, { replace: true });
  }, [sp, setSp]);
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
  const lang = useLang();
  const stmtCols = useMemo(() => dbStmtCols(lang), [lang]);
  const stmtDt = useDataTable<SlowQueryRow>({
    storageKey: 'databases-top-statements', columns: stmtCols,
    rows: stmtsQ.data ?? [], initialSort: { id: 'total', dir: 'desc' },
  });
  // Süzgeçleri birlikte siler — "Clear" düğmesi ve tablo içi "Filtreleri
  // temizle" AYNI URL yazımı (replace:true). 2026-12-18 (tur 2, madde 3) —
  // arama (?q) ve eski ?msys de silinir: eskiden Clear'dan sonra tablo
  // şeritteki aramayla süzülü kalabiliyordu. compare bir görünüm seçeneği,
  // süzgeç değil: korunur.
  const clearFilters = () => setSp(prev => {
    const next = new URLSearchParams(prev);
    for (const k of ['dbsys', 'dbname', 'dbinst', 'dbcaller', 'q', 'msys']) next.delete(k);
    return next;
  }, { replace: true });
  const searchRaw = sp.get('q') ?? '';
  const setSearch = (v: string) => setSp(prev => {
    const next = new URLSearchParams(prev);
    if (v.trim()) next.set('q', v); else next.delete('q');
    return next;
  }, { replace: true });
  // v0.10.954 — tablo standardı T12: ifade tablosunun yükleniyor / hata /
  // boş durumu tablonun İÇİNDE, başlık durur. dbsys/dbname sunucu isteğine
  // gidiyor: biri etkinken 0 satır "eşleşme yok" (+ Filtreleri temizle).
  // Hata eskiden hiçbir şey çizmiyordu; tablo artık her durumda durduğu
  // için boş sanılmasın diye hata satırı.
  const stmtState: Omit<DataTableStateProps<SlowQueryRow>, 'dt'> =
    stmtsQ.isPending ? { kind: 'loading', skeletonRows: 5 }
    : stmtsQ.isError ? { kind: 'error', error: stmtsQ.error, onRetry: () => void stmtsQ.refetch() }
    : (dbsys || dbname || dbcaller) ? { kind: 'no-match', message: tKey('dbList.stmt.empty', lang), onClearFilters: clearFilters }
    : { kind: 'empty', message: tKey('dbList.stmt.empty', lang) };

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
      // satırları bu boyutu hiç taşımaz". Panel FİLTRELENMEZ, GİZLENİR;
      // 2026-12-18'den beri gizli panel hiç çizilmez (aşağıdaki render).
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
    // 2026-12-18 — çizilmeyen panel için ufuk beyanı da yok (db.name süzgeci
    // paneli gizler → 0 satır sayılır).
    () => receiverHorizonNotice(windowSec, ov?.receiverHorizonDays, dbname ? 0 : receiverRows.length, lang),
    [windowSec, ov?.receiverHorizonDays, receiverRows.length, dbname, lang],
  );
  const spanNotice = useMemo(
    () => (ov?.source === 'raw' ? spanHorizonNotice(windowSec, ov?.spanHorizonDays, lang) : null),
    [windowSec, ov?.source, ov?.spanHorizonDays, lang],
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

  const filtersOn = !!(dbsys || dbname || dbinst || dbcaller || searchRaw.trim());

  // v0.9.433 — Messaging'in kıyasının birebiri; v0.10.1025 (R1) — prior aynı sayıda 5 dk kova,
  // süren pencerede dolu kısma oranlanır. 2026-12-19 (D2) — tek tanım, iki yer (aşağıda).
  const compareButton = (
    <ShButton variant="secondary" size="xs" aria-pressed={compare}
      title={tKey('dbList.compareTip', lang)}
      onClick={() => setCompare(!compare)}>
      {tKey('dbList.compare', lang)}
    </ShButton>
  );

  return (
    <>
      <Topbar title={tn('nav.databases')} range={range} onRangeChange={setRange} envApplies />
      {/* Liste şablonu FAZ 4 (list-page-audit §5.1, K6). 2026-12-18 (tur 2,
          madde 3) — HER SÜZGEÇ TEK DENETİM: arama (?q) bu şeritte; System
          (?dbsys), Database (?dbname), Instance (?dbinst), Top callers
          (?dbcaller) yalnız tablo başlık hunilerinde. Kalkan kopyalar: şeritteki
          "All types" ve "All db names" seçicileri (hunilerle aynı URL anahtarı)
          ve tablonun kendi şeridi (System ?msys + arama + "N of M"). */}
      <ListPage card={false}
        search={(
          <Input type="search" className={FIELD_SURFACE} value={searchRaw}
            onChange={e => setSearch(e.target.value)}
            placeholder={tKey('dbList.search', lang)} aria-label={tKey('dbList.search', lang)}
            style={{ width: 280 }} />
        )}
        // v0.9.405 — URL-state taşıyan sayfa görünüm kaydedebilmeli (saved_views, Endpoints emsali).
        saved={<SavedViewsBar page="databases" variant="compact" />}
        // Clear yalnız süzgeç etkinken; compare'i korur.
        actions={(
          <>
            {filtersOn && (
              <Button variant="secondary" onClick={clearFilters}>{tKey('dbList.clear', lang)}</Button>
            )}
            <Link to="/databases/slow-queries" className="sec" title={tKey('dbList.allStmtTip', lang)}>
              <Turtle size={14} strokeWidth={1.75} /> {tr('stmt.allStatements')} →
            </Link>
          </>
        )}
        // 2026-12-19 (tasarım turu D2) — kıyas düğmesi ListPage'in tablo üstü satırından (viewOptions)
        // bölüm başlığı satırına taşındı (aşağıda, DependenciesTable extraControls); "Kolonlar ▾" da
        // aynı satırda. Davranış ve URL (?compare=prior) aynı. Tablo çizilemediğinde (okuma hatası /
        // boş yanıt) düğme eski yerinde kalır: ?compare=prior ile düşen okuma sayfadan kapatılabilsin.
        viewOptions={!ov && !q.isPending ? compareButton : undefined}
        >
        {/* v0.9.834 — KPI şeridi + grafikler + doygunluk karosu KALDIRILDI
            (operatör); doygunluk verisi receiver detayında yaşıyor. */}
        {/* v0.9.821 — DÜRÜSTLÜK ŞERİTLERİ, yalnız gerçekten geçerliyken.
            2026-12-18 (tur 2, madde 7) — her biri tek cümle; ayrıntı HelpTip'te. */}
        {ov?.source === 'raw' && (
          <HonestyStrip info help={tKey('dbList.rawHelp', lang)
            + (ov?.receiversSkipped === 'env' ? ' ' + tKey('dbList.rawHelpRecv', lang) : '')}>
            {tf('dbList.raw', lang, { env })}
          </HonestyStrip>
        )}
        {ov?.rowsCapped && (
          <HonestyStrip help={tKey('dbList.rowsCappedHelp', lang)}>
            {tf('dbList.rowsCapped', lang, { n: fmtNum(ov.rowLimit ?? 0) })}
          </HonestyStrip>
        )}
        {ov?.receiversCapped && (
          <HonestyStrip help={tKey('dbList.recvCappedHelp', lang)}>
            {tf('dbList.recvCapped', lang, { n: fmtNum(ov.receiverLimit ?? 0) })}
          </HonestyStrip>
        )}
        {/* v0.10.18 (F0.9a) — UFUK BEYANLARI, yalnız pencere ufku aştığında. */}
        {spanNotice && <HonestyStrip>{spanNotice.text}</HonestyStrip>}
        {receiverNotice?.kind === 'declares-limit' && <HonestyStrip>{receiverNotice.text}</HonestyStrip>}
        {q.isPending && <TableSkeleton rows={8} cols={11} wideFirst />}
        {q.isError && (ov
          ? <div className="dep-prob-note">{tKey('dbList.loadFailed', lang)}</div>
          : <QueryError error={q.error} onRetry={() => void q.refetch()} />)}
        {ov && (
          <>
            {compare && ov.priorFailed && <div className="dep-prob-note">{tf('readErr.short', lang, { name: tKey('unread.prior', lang) })}</div>}
            {/* v0.10.1027 — işaret kümesi eksik olabilir (tarama tavanı). */}
            {problemsQ.data?.truncated && (
              <HonestyStrip>{tKey('dbList.probTruncated', lang)}</HonestyStrip>
            )}
            {problemsLoadFailed && (
              <div className="dep-prob-note">{tKey('dbList.probFailed', lang)}</div>
            )}
            {/* v0.10.954 — T12: boş / eşleşme yok tablonun İÇİNDE. v0.10.1025 —
                compare geçer (pin: databases/compareWiring.pin.test.ts).
                2026-12-18 (tur 2) — şerit sayfada (hideFilterStrip); trend env'e
                göre daralmaz, başlık söyler (trendNote). */}
            {/* 2026-12-19 (D2) — bölüm başlığı + kıyas + "Kolonlar ▾" TEK satır (head + extraControls). */}
            <DependenciesTable rows={tableRows} kind="db" range={range} compare={compare} busy={q.isPlaceholderData}
              rowHref={databasePageHref} hideFilterStrip
              head={<SectionHeader title={`${tKey('dbList.spanTitle', lang)} (${callerCountLabel})`}
                help={tKey('dbList.spanHelp', lang)} />}
              extraControls={compareButton}
              trendNote={env ? tKey('dbList.trendAllEnvs', lang) : undefined}
              reorderable renderHeadLabel={renderDbHead}
              state={filtersOn
                ? { kind: 'no-match', onClearFilters: clearFilters }
                : { kind: 'empty', message: tKey('dbList.spanEmpty', lang) }} />

            {/* 2026-12-18 (operatör: "Receiver paneli veri yokken açılmasın") —
                gösterilecek receiver satırı yoksa (hiç yok, System süzgeci hepsini
                eledi ya da db.name süzgeci açık: receiver satırları db.name
                taşımaz, v0.9.821) panel HİÇ çizilmez: başlık, boş tablo, sebep
                yok; satır gelince kendiliğinden belirir. Yükleme sürerken de
                çizilmez (ov yokken bu blok yok). TEK istisna: receiver okuması
                DÜŞTÜYSE (receiversFailed) bu "veri yok" değildir — tek kısa
                "kullanılamıyor" satırı. Dolu panel dar kolonlarla (System ·
                Instance · Problems). v0.10.1025 — bu mount compare BİLEREK
                geçmez (pin: compareWiring.pin.test.ts). */}
            {ov.receiversFailed && (
              <div className="dep-prob-note" data-testid="db-recv-failed">{tKey('dbList.recvFailed', lang)}</div>
            )}
            {!dbname && receiverRows.length > 0 && (
              <div className="dep-sec-gap">
                <SectionHeader title={`${tKey('dbList.recvTitle', lang)} (${receiverRows.length})`}
                  help={tKey('dbList.recvHelp', lang)} />
                <DependenciesTable rows={receiverRows.map(toRow)} kind="db" range={range}
                  storageKey="deps-db-receivers" receiverColumns hideFilterStrip
                  rowHref={databasePageHref}
                  state={{ kind: 'no-match', onClearFilters: clearFilters }} />
              </div>
            )}

            {/* v0.9.763 (mockup dilim 2) — EN PAHALI İFADELER sayfanın içinde. */}
            <div className="dep-sec-gap">
              <SectionHeader
                title={`${tKey('dbList.stmt.title', lang)}${dbname ? ` · ${dbname}` : dbsys ? ` · ${dbsys}` : ''} (${tKey('dbList.stmt.top10', lang)})`}
                help={tKey('dbList.stmt.help', lang)}
                note={stmtUnapplied ? tf('dbStmt.notApplied', lang, { f: stmtUnapplied }) : undefined} />
              {/* v0.9.874 (MT12) — önce kap, sonra primitif. */}
              <div className="table-wrap soft-wait" aria-busy={stmtsQ.isPlaceholderData}>
                <table {...stmtDt.tableProps}>
                  <DataTableColgroup dt={stmtDt} />
                  <DataTableHead dt={stmtDt} />
                  <tbody>
                    {stmtDt.sortedRows.length === 0 ? <DataTableState dt={stmtDt} {...stmtState} /> : stmtDt.sortedRows.map((r, i) => {
                      /* v0.10.933 (T2) — stmtHash'siz satır açılmaz. v0.10.1414 — açılan satır gerçek link. */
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
                        {/* 2026-12-19 (tasarım turu D5) — sayı ortak biçimle (üst tablo gibi "9.0K"), ham "4200" değil. */}
                        <DataTableCell dt={stmtDt} col="count" row={r} value={compact(r.count, lang)} />
                        <DataTableCell dt={stmtDt} col="p95" row={r} value={duration(r.p95Ms, lang)} />
                        <DataTableCell dt={stmtDt} col="total" row={r}><b>{duration(r.totalMs, lang)}</b></DataTableCell>
                        {/* v0.9.821 — ÇOK-DB BELİRSİZLİK İŞARETİ: gösterilen ad onlardan BİRİ.
                            2026-12-19 (D5) — metin kolonu: başlık gibi sola yaslı (eskiden hücre sağda). */}
                        <td>
                          {r.dbName
                            ? <>
                                {r.dbName}
                                {r.dbNameCount > 1 && (
                                  <span className="dep-sec-note" title={tf('dbList.stmt.multiDb', lang, { n: r.dbNameCount })}>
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

// SectionHeader — 2026-12-18 (tur 2, madde 7): kısa başlık + HelpTip (+ soluk
// not). Eskiden başlığın altında kalıcı bir açıklama cümlesi vardı.
function SectionHeader({ title, help, note }: {
  title: string;
  help: string;
  /** 2026-12-18 (D1) — uygulanmayan süzgeç beyanı; başlık satırında soluk. */
  note?: string;
}) {
  return (
    <div className="dep-sec-head">
      <span>{title}</span>
      <HelpTip text={help} />
      {note && <span data-testid="stmt-unapplied" className="dep-sec-note">· {note}</span>}
    </div>
  );
}

// HonestyStrip — kaynak / tavan şeritlerinin tek görsel dili (v0.9.821).
// 2026-12-18 (tur 2) — tek cümle; ayrıntı (varsa) HelpTip'te.
function HonestyStrip({ info = false, help, children }: { info?: boolean; help?: string; children: ReactNode }) {
  return (
    <div className={info ? 'dep-strip dep-strip--info' : 'dep-strip'}>
      <span>{children}</span>
      {help && <HelpTip text={help} />}
    </div>
  );
}
