// inboxRowActions — Problemler satır ⋯ menüsünün saf eylem listesi (liste şablonu K27 (a),
// 2026-12-18). Rol kapısı bugünkü satır içi düğmelerle aynı: Üstlen / yeniden ata yalnız
// alarm probleminde ve editor+; karar eylemleri imzalı satırda ve editor+; okuma eylemleri
// herkese. Adlar SENTETİK.
import { describe, it, expect, vi } from 'vitest';
import { inboxRowActions, inboxRowServiceHref, inboxRowTeam, type InboxRowActionsInput } from './inboxRowActions';
import type { InboxItem } from '@/lib/types';

const PROBLEM = {
  id: 'problem:p1', kind: 'problem', source: 'Alert rule', priority: 'P1', severity: 'critical',
  service: 'svc-a', title: 't', startedAt: 1, lastSeen: 2, status: 'open', ownerTeam: 'team-a', eventCount: 3,
  problem: { id: 'p1', ruleId: 'r', metric: 'error_rate', value: 1, threshold: 0.5 },
} as InboxItem;
const EXC = {
  id: 'exception:fp1', kind: 'exception', source: 'Exception', priority: 'P2', severity: 'warning',
  service: 'svc-b', title: 'E', startedAt: 1, lastSeen: 2, status: 'new', sreTeam: 'team-sre',
  exception: { fingerprint: 'fp1', type: 'E', message: 'm', occurrences: 4 },
} as InboxItem;

const on = () => ({ take: vi.fn(), reassign: vi.fn(), verdict: vi.fn(), toggleSignals: vi.fn(), setTeam: vi.fn() });
const input = (over: Partial<InboxRowActionsInput> = {}): InboxRowActionsInput => ({
  it: PROBLEM, lang: 'tr', canTriage: true, userEmail: 'op@x', hasVerdictSubject: true,
  verdictPending: false, assignBusy: false, signalsOpen: false, teamFilter: '', serviceHref: '/service?name=svc-a', on: on(), ...over,
});
const keys = (i: InboxRowActionsInput) => inboxRowActions(i).map(a => a.key);

describe('inboxRowActions', () => {
  it('editor + alarm problemi: altı eylem mockup sırasıyla (+ yeniden ata), okuma grubu ayraçla', () => {
    const acts = inboxRowActions(input());
    expect(acts.map(a => a.label)).toEqual([
      'Üstlen', 'Atananı değiştir…', 'Gerçek problem', 'Problem değil', 'Sinyalleri göster (3)', 'Servise git', 'Bu takıma süz: team-a',
    ]);
    expect(acts.find(a => a.key === 'signals')?.separated).toBe(true);
    expect(acts.find(a => a.key === 'service')?.href).toBe('/service?name=svc-a');
  });

  it('her eylem bugünkü işleyiciyi çağırır', () => {
    const i = input();
    const by = (k: string) => inboxRowActions(i).find(a => a.key === k)!;
    by('take').run!(); expect(i.on.take).toHaveBeenCalledWith('p1');
    by('reassign').run!(); expect(i.on.reassign).toHaveBeenCalledWith('p1', '');
    by('real').run!(); expect(i.on.verdict).toHaveBeenCalledWith('real');
    const choice = { reason: 'expected' as const, note: '', permanent: false };
    by('noise').run!(choice); expect(i.on.verdict).toHaveBeenCalledWith('noise', choice);
    by('signals').run!(); expect(i.on.toggleSignals).toHaveBeenCalled();
    by('team').run!(); expect(i.on.setTeam).toHaveBeenCalledWith('team-a');
  });

  it('viewer: yazma eylemi yok (bugünkü düğmeler gibi), okuma eylemleri var', () => {
    expect(keys(input({ canTriage: false }))).toEqual(['signals', 'service', 'team']);
  });

  it('Üstlen bugünkü AssigneeCell kuralı: kendine atanmışsa ya da e-posta yoksa yok', () => {
    expect(keys(input({ it: { ...PROBLEM, assignee: 'op@x' } }))).not.toContain('take');
    expect(keys(input({ userEmail: '' }))).not.toContain('take');
    expect(keys(input({ userEmail: '' }))).toContain('reassign');
  });

  it('karar: işaretli seçenek ve yazım sürerken devre dışı; imzasız satırda yok', () => {
    const acts = inboxRowActions(input({ verdict: 'real' }));
    expect(acts.find(a => a.key === 'real')?.disabled).toBe(true);
    expect(acts.find(a => a.key === 'noise')?.disabled).toBe(false);
    expect(inboxRowActions(input({ verdictPending: true })).filter(a => a.key === 'real' || a.key === 'noise').every(a => a.disabled)).toBe(true);
    expect(keys(input({ hasVerdictSubject: false }))).not.toContain('real');
  });

  it('exception satırı: Üstlen yok; takım SRE\'den; etkin takım süzgecinde "kaldır"', () => {
    const i = input({ it: EXC, signalsOpen: null, teamFilter: 'team-sre' });
    expect(keys(i)).toEqual(['real', 'noise', 'service', 'team']);
    const team = inboxRowActions(i).find(a => a.key === 'team')!;
    expect(team.label).toBe('Ekip süzgecini kaldır');
    team.run!(); expect(i.on.setTeam).toHaveBeenCalledWith('');
  });

  it('çok ekipli satırda tek takım yok → süzme eylemi yok; açık sinyal "gizle"', () => {
    expect(inboxRowTeam({ ...EXC, teams: ['a', 'b'] })).toBe('');
    expect(keys(input({ it: { ...PROBLEM, teams: ['a', 'b'] } }))).not.toContain('team');
    expect(inboxRowActions(input({ signalsOpen: true })).find(a => a.key === 'signals')?.label).toBe('Sinyalleri gizle');
  });

  it('servis bağlantısı: servis öznesinde var, db öznesinde ve sentetik serviste yok', () => {
    expect(inboxRowServiceHref(PROBLEM, {}, false)).toContain('svc-a');
    expect(inboxRowServiceHref({ ...PROBLEM, service: 'db:pg@orders', subjectKind: 'db' }, {}, false)).toBeNull();
    expect(inboxRowServiceHref(PROBLEM, {}, true)).toBeNull();
  });
});
