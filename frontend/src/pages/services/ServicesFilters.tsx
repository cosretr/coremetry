// ServicesFilters — /services birincil süzgeç satırı + "More filters" bölümü.
// Değerler URL'de (useServicesPage); burada yalnız çizim ve teknoloji menüsü.
import { useMemo, useState } from 'react';
import { cn } from 'cn';
import { ServicePicker } from '@/components/ServicePicker';
import { friendlyLanguageName } from '@/components/ServiceRuntimeBadge';
import { Button } from '@/components/ui/Button';
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/coremetry/overlay';
import { PageControls } from '@/components/coremetry/PageControls';
import { MoreFilters } from '@/components/coremetry/MoreFilters';
import { FIELD_SURFACE } from '@/components/coremetry/Field/fieldSurface';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { Input } from '@/components/shadcn/input';
import { Checkbox } from '@/components/shadcn/checkbox';
import { teamOptionsCI } from '@/lib/teamOptions';
import { useT } from '@/lib/i18n';
import type { useServicesPage } from './useServicesPage';

type FilterState = Pick<ReturnType<typeof useServicesPage>,
  'uf' | 'setUf' | 'serviceFilter' | 'setServiceFilter' | 'apply' | 'reset' | 'pickerMeta' | 'catalog' | 'runtimes'
  | 'clusterOptions' | 'namespaceOptions' | 'compare' | 'setCompare' | 'sortBy'>;

// Bileşen hep bağlı, satırlar yalnız `show` iken çizilir: teknoloji menüsünün
// açıklığı boş sonuçlu yeniden yüklemede (satırlar gizlenip gelirken) korunur.
export function ServicesFilters({ show, state: p }: { show: boolean; state: FilterState }) {
  const tn = useT();
  const { uf, setUf, apply, reset } = p;
  // Takım seçenekleri katalogdan, büyük/küçük harf duyarsız tekil.
  const ownerTeamOptions = useMemo(
    () => teamOptionsCI(Object.values(p.catalog).map(m => m.ownerTeam)), [p.catalog]);
  const sreTeamOptions = useMemo(
    () => teamOptionsCI(Object.values(p.catalog).map(m => m.sreTeam)), [p.catalog]);
  // Teknoloji: rozet eşlemesindeki dillerden (yeni istek yok); URL'deki seçili değer listede yoksa da gösterilir.
  // Çoklu seçim (?tech=java,dotnet); boş = hepsi. Sayı = o dildeki servis sayısı.
  const techSel = useMemo(() => new Set(uf.tech ? uf.tech.split(',').filter(Boolean) : []), [uf.tech]);
  const techOptions = useMemo(() => {
    const n = new Map<string, number>();
    for (const rt of Object.values(p.runtimes ?? {})) {
      const l = (rt.language ?? '').trim().toLowerCase();
      if (l) n.set(l, (n.get(l) ?? 0) + 1);
    }
    for (const v of techSel) if (!n.has(v)) n.set(v, 0);
    return [...n].map(([value, count]) => ({ value, label: friendlyLanguageName(value) || value, count }))
      .sort((a, b) => a.label.localeCompare(b.label));
  }, [p.runtimes, techSel]);
  const techAll = techSel.size === 0;
  const [techOpen, setTechOpen] = useState(false);
  const setTech = (v: string) => setUf({ tech: v });
  const setTechSet = (s: Set<string>) => setTech(s.size === 0 || s.size === techOptions.length ? '' : [...s].sort().join(','));
  if (!show) return null;

  return (
    <>
      <PageControls sticky>
        <ServicePicker value={p.serviceFilter} onChange={p.setServiceFilter}
          onEnter={apply}
          placeholder="Filter services…" width={220} optionMeta={p.pickerMeta} />
        {/* Takım seçimi sunucuda ad izin listesine çözülür: süzgeç tüm sayfalarda doğru. */}
        <NativeSelect size="sm" className={cn('svc-team-select', FIELD_SURFACE)} value={uf.ownerTeam}
          onChange={e => setUf({ ownerTeam: e.target.value })}>
          <NativeSelectOption value="">All owner teams</NativeSelectOption>
          {ownerTeamOptions.map(t => (
            <NativeSelectOption key={t} value={t}>{t}</NativeSelectOption>
          ))}
        </NativeSelect>
        <NativeSelect size="sm" className={cn('svc-team-select', FIELD_SURFACE)} value={uf.sreTeam}
          onChange={e => setUf({ sreTeam: e.target.value })}>
          <NativeSelectOption value="">All SRE teams</NativeSelectOption>
          {sreTeamOptions.map(t => (
            <NativeSelectOption key={t} value={t}>{t}</NativeSelectOption>
          ))}
        </NativeSelect>
        {/* Seçenek yokken de görünür: runtime eşlemesi gecikince süzgeç kaybolmasın. */}
        <DropdownMenu open={techOpen} onOpenChange={setTechOpen}>
          <DropdownMenuTrigger asChild>
            <Button variant="secondary" size="sm" aria-label={tn('services.f.tech')}>
              {tn('services.f.tech')}: {techAll ? tn('services.f.techAll')
                : techOptions.filter(o => techSel.has(o.value)).map(o => o.label).join(', ')} ▾
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start">
            <DropdownMenuItem onSelect={() => setTech('')}>{tn('services.f.techAll')}</DropdownMenuItem>
            {techOptions.map(o => (
              <DropdownMenuCheckboxItem key={o.value} checked={!techAll && techSel.has(o.value)}
                onSelect={e => e.preventDefault()}
                onCheckedChange={() => {
                  const s = new Set(techSel);
                  if (s.has(o.value)) s.delete(o.value); else s.add(o.value);
                  setTechSet(s);
                }}>
                {o.label} <span className="cell-faint">{o.count}</span>
              </DropdownMenuCheckboxItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
        {/* Search son süzgecin arkasında; `data-pc-pin`: telefonda panele katlanmaz. Reset sağda. */}
        <span className="search-go" data-pc-pin>
          <Button variant="primary" onClick={apply}
                  title="Search server-side for matching services">Search</Button>
        </span>
        <Button variant="secondary" className="pc-push" onClick={reset}>Reset</Button>
      </PageControls>
      {/* İkincil süzgeçler; bölüm biri seçiliyken kendiliğinden açık gelir. */}
      <MoreFilters activeCount={[uf.minSpans, uf.minP99, uf.cluster, uf.namespace, uf.err, p.compare].filter(Boolean).length}>
        <div className="facetbar">
          <span className="svc-num-field">
            <Input className={FIELD_SURFACE} placeholder="Min spans" aria-label="Minimum spans" value={uf.minSpans} type="number"
              onChange={e => setUf({ minSpans: e.target.value })}
              onKeyDown={e => { if (e.key === 'Enter') apply(); }} />
          </span>
          <span className="svc-num-field">
            <Input className={FIELD_SURFACE} placeholder="Min P99 (ms)" aria-label="Minimum P99 latency in milliseconds" value={uf.minP99} type="number"
              onChange={e => setUf({ minP99: e.target.value })}
              onKeyDown={e => { if (e.key === 'Enter') apply(); }} />
          </span>
          {/* Cluster seçimi ham span yoluna gider (MV'de cluster boyutu yok). */}
          <NativeSelect className={cn('svc-scope-select', FIELD_SURFACE)} value={uf.cluster}
            onChange={e => setUf({ cluster: e.target.value })}
            title={p.clusterOptions.length === 0
              ? 'No clusters detected — set k8s.cluster.name / openshift.cluster.name on your OTel SDK resource attrs'
              : `${p.clusterOptions.length} cluster${p.clusterOptions.length === 1 ? '' : 's'} detected`}>
            <NativeSelectOption value="">All clusters{p.clusterOptions.length > 0 ? ` (${p.clusterOptions.length})` : ''}</NativeSelectOption>
            {p.clusterOptions.map(c => (
              <NativeSelectOption key={c} value={c}>{c}</NativeSelectOption>
            ))}
          </NativeSelect>
          <NativeSelect className={cn('svc-scope-select', FIELD_SURFACE)} value={uf.namespace}
            onChange={e => setUf({ namespace: e.target.value })}
            title={p.namespaceOptions.length === 0
              ? 'No namespaces detected — set service.namespace / k8s.namespace.name on your OTel SDK resource attrs'
              : `${p.namespaceOptions.length} namespace${p.namespaceOptions.length === 1 ? '' : 's'} detected`}>
            <NativeSelectOption value="">All namespaces{p.namespaceOptions.length > 0 ? ` (${p.namespaceOptions.length})` : ''}</NativeSelectOption>
            {p.namespaceOptions.map(ns => (
              <NativeSelectOption key={ns} value={ns}>{ns}</NativeSelectOption>
            ))}
          </NativeSelect>
          <label className="svc-check">
            <Checkbox checked={uf.err} onCheckedChange={v => setUf({ err: v === true })} />
            Errors only
          </label>
          {/* p99Delta sıralaması kıyası gerektirir: kutu o sırada kilitli-açık. */}
          <label className="svc-check"
            title={p.sortBy === 'p99Delta'
              ? 'P99 Δ sıralaması önceki-pencere kıyasını zorunlu kılar'
              : 'Her satıra önceki eş-uzunluk pencerenin değerlerini getirir'}>
            <Checkbox checked={p.compare} disabled={p.sortBy === 'p99Delta'}
              onCheckedChange={v => p.setCompare(v === true)} />
            {tn('services.f.compare')}
          </label>
        </div>
      </MoreFilters>
    </>
  );
}
