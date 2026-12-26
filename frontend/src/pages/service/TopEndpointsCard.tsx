import { useMemo } from 'react';
import { stopRowClick } from '@/lib/a11y'; // v0.10.455 (dış denetim D3 dilim 3); v0.10.1414 satır linki
import { rowClickHandlers, fmtNum } from '@/lib/utils';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { useEffect } from 'react';
import { endpointDetailHref } from '@/pages/endpoints/endpointParam';
import { encodeRange } from '@/lib/urlState';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableState, type DataTableStateProps } from '@/components/ui/DataTable';
import type { DataTableColumn } from '@/lib/dataTable';
import type { EndpointRow, TimeRange } from '@/lib/types';
import { ScopeNote } from './ScopeNote';
import { useCardScope } from './useCardScope';
import { t as tl, tf, useLang, type Lang } from '@/lib/i18n'; // v0.10.2315 — kart metni arayüz dilinde (TR aynı)

// TopEndpointsCard — v0.9.377, redesign D1 (operatör şartı; mockup
// af7419e5). Overview'un sol geniş hücresinde OpsCard'ın yerini alır:
// GİRİŞ span'lerinden (server+consumer; HTTP + RPC birleşik, bundle'ın
// endpoints slotu) toplam wall-clock payına göre sıralı ilk 10 satır —
// "en pahalı giriş noktası üstte", DB panelinin zihinsel modeli.
// v0.10.2721: yeni görünümde endpoint yokken kart durur, tek cümle yazar (`state`).
// Klasik sayfada OpsCard SİLİNMEDİ: endpoints boş dönerse (giriş span'i olmayan
// servis, eski backend) Overview eski karta düşer — tek-commit revert
// sözleşmesinin dosya hali. Satır tıkı /traces'a (OpsCard davranışı);
// D3 dilimi peek drawer'ı bunun ÜSTÜNE ekleyecek.

// v0.10.929 (K5) — sağlıklı dal nötr (b-gray); eşikler değişmedi, renk yalnız sapmaya.
function errBadge(rate: number): string {
  return `badge ${rate > 5 ? 'b-err' : rate > 1 ? 'b-warn' : 'b-gray'}`;
}

const totalTimeOf = (r: EndpointRow) => r.calls * r.avgMs;

// v0.10.2315 — kolon etiketleri dile göre, render anında (EN katalog tembel).
const epCols = (lang: Lang): DataTableColumn<EndpointRow>[] => [
  { id: 'path', label: 'Endpoint', sortValue: r => r.path, naturalDir: 'asc', width: 250 },
  { id: 'calls', label: 'Calls', sortValue: r => r.calls, numeric: true, width: 74 },
  { id: 'err', label: 'Err %', sortValue: r => r.errorRate, numeric: true, width: 72 },
  { id: 'p50', label: 'P50', sortValue: r => r.p50Ms ?? 0, numeric: true, width: 70 },
  { id: 'p99', label: 'P99', sortValue: r => r.p99Ms, numeric: true, width: 74 },
  { id: 'share', label: tl('ov.ep.share', lang), sortValue: totalTimeOf, numeric: true, width: 110 },
];

// v0.10.1424 — Calls column uses the shared fmtNum (K/M/B/T); the local K/M
// copy is gone.

export function TopEndpointsCard({ service, range, endpoints, hrefOf, state }: {
  service: string; range: TimeRange; endpoints: EndpointRow[];
  /** Yeni görünüm (entityTrio): satır / ad hedefi (ör. /e/endpoint/…). Verilmezse klasik /endpoint detayı. */
  hrefOf?: (r: EndpointRow) => string;
  /** v0.10.2721 — satır yokken tablonun içindeki durum (yeni görünüm; klasik Overview kartı boşken çizmez). */
  state?: Omit<DataTableStateProps<EndpointRow>, 'dt'>;
}) {
  const lang = useLang();
  const cols = useMemo(() => epCols(lang), [lang]);
  const rangeParam = encodeRange(range);
  // v0.9.1086 (operatör isteği): satır tıkı artık DOĞRUDAN /endpoint
  // detay sayfasına gider — v0.9.379'un peek drawer'ı ("drawer açılıp
  // tam analiz demek gerekiyor" iki-adımı) kaldırıldı. Sayfanın env/
  // cluster kapsamı ve range detaya aynen taşınır (v0.9.965 pencere
  // taşıma sınıfı). Bu liste GİRİŞ span'lerinin ham yollarıdır — sig
  // (imza-gruplu) DEĞİL.
  const [params] = useSearchParams();
  const unapplied = useCardScope(); // bundle'ın endpoint listesi ne ortama ne cluster'a daralır
  const navigate = useNavigate();
  // v0.10.1414 — adres ayrı: satırın birincil hücresi bu adrese GERÇEK
  // <Link> (Ctrl/⌘/orta tık yeni sekme, "bağlantıyı kopyala"); düz tık,
  // klavye Enter/o ve eski ?ep= yönlendirmesi aynı adrese gider.
  const epHref = (path: string) => endpointDetailHref(
    { service, path, sig: false },
    {
      range: rangeParam,
      env: params.get('env') ?? undefined,
      cluster: params.get('cluster') ?? undefined,
    });
  const gotoEp = (path: string) => navigate(epHref(path));
  // Eski ?ep= derin linkleri (v0.9.379-1085 arası kopyalananlar) drawer
  // yerine detaya YÖNLENDİRİLİR — legacyEndpointTarget emsali: redirect,
  // compat shim değil; drawer'ı yazan hiçbir kod kalmadı.
  const epParam = params.get('ep');
  useEffect(() => {
    if (epParam) gotoEp(epParam);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [epParam]);
  const dt = useDataTable<EndpointRow>({
    storageKey: 'svc-ov-endpoints',
    columns: cols,
    rows: endpoints,
    initialSort: { id: 'share', dir: 'desc' },
    onOpen: (r) => (hrefOf ? navigate(hrefOf(r)) : gotoEp(r.path)),
  });
  // Bar ölçeği görünen kümenin maksimumuna göre — pay göreli okunur.
  const maxTime = useMemo(
    () => endpoints.reduce((m, r) => Math.max(m, totalTimeOf(r)), 0),
    [endpoints]);
  return (
    <div className="card">
      <div className="ov-card-h">
        <h3>Top endpoints</h3>
        <span className="badge b-gray" style={{ marginLeft: 8 }}
          title={tl('ov.ep.badgeTip', lang)}>
          {tl('ov.ep.badge', lang)}
        </span>
        <ScopeNote {...unapplied} />
        <span className="ov-right">
          {endpoints.length > 0 && <Link className="ov-sub" to={`/endpoints?service=${encodeURIComponent(service)}&range=${rangeParam}`}>
            {tl('ov.viewAll', lang)}
          </Link>}
        </span>
      </div>
      <div style={{ overflowX: 'auto' }}>
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...(state ?? { kind: 'empty' })} /> : dt.sortedRows.slice(0, 10).map((r, i) => {
              const share = maxTime > 0 ? totalTimeOf(r) / maxTime : 0;
              const href = hrefOf ? hrefOf(r) : epHref(r.path);
              return (
                <tr key={r.path} {...dt.rowProps(i)}
                    {...rowClickHandlers(href, () => navigate(href))}>
                  <td><Link to={href} onClick={stopRowClick} className="mono cell-link cell-link--block" title={r.path}>{r.path}</Link></td>
                  <td className="num">{fmtNum(r.calls)}</td>
                  <td className="num"><span className={errBadge(r.errorRate)}>{r.errorRate.toFixed(1)}%</span></td>
                  <td className="num">{r.p50Ms != null ? `${r.p50Ms.toFixed(0)} ms` : '—'}</td>
                  <td className="num">{r.p99Ms.toFixed(0)} ms</td>
                  <td>
                    <div title={tf('ov.ep.shareTip', lang, { m: (totalTimeOf(r) / 60000).toFixed(1) })}
                      style={{
                        height: 7, borderRadius: 2,
                        width: `${Math.max(4, share * 100)}%`,
                        background: r.errorRate > 1
                          ? 'linear-gradient(90deg, var(--warn), color-mix(in srgb, var(--warn) 35%, transparent))'
                          : 'linear-gradient(90deg, var(--teal), color-mix(in srgb, var(--teal) 35%, transparent))',
                      }} />
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}
