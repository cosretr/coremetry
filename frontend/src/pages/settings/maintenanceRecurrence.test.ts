import { describe, it, expect } from 'vitest';
import type { MaintenanceRecurrence } from '@/lib/api';
import { endNote, newDraft, occurrenceText, ruleDetail, ruleFromDraft, ruleLabel } from './maintenanceRecurrence';

const TZ = 'Europe/Istanbul';
const rule = (p: Partial<MaintenanceRecurrence> = {}): MaintenanceRecurrence =>
  ({ freq: 'daily', from: '02:00', to: '04:00', tz: TZ, since: '2027-01-04', ...p });
const draft = () => newDraft(new Date(2027, 0, 3, 12), TZ); // Pazar

describe('ruleFromDraft', () => {
  it('sıklığa ait olmayan alanı ve boş bitiş gününü hiç göndermez', () => {
    expect(ruleFromDraft(draft())).toEqual(rule({ since: '2027-01-03' }));
    expect(ruleFromDraft({ ...draft(), freq: 'weekly' })).toEqual(rule({ since: '2027-01-03', freq: 'weekly', days: [7] }));
    expect(ruleFromDraft({ ...draft(), freq: 'monthly', day: 'last', until: '2027-06-30' }))
      .toEqual(rule({ since: '2027-01-03', freq: 'monthly', day: 'last', until: '2027-06-30' }));
  });
  it('günleri sıralar', () => {
    expect(ruleFromDraft({ ...draft(), freq: 'weekly', days: [3, 1] })).toMatchObject({ days: [1, 3] });
  });
  it.each([
    [{ freq: 'weekly' as const, days: [] }, /at least one day/],
    [{ from: '2:00' }, /HH:MM/], [{ to: '24:00' }, /HH:MM/],
    [{ tz: ' ' }, /Time zone/], [{ since: '' }, /First day/],
    [{ until: '2026-01-01' }, /before the first day/],
  ])('eksik taslak cümle döner: %o', (patch, want) => {
    expect(ruleFromDraft({ ...draft(), ...patch })).toMatch(want);
  });
});

describe('metinler', () => {
  it('endNote: ertesi gün ve tam gün yazılır', () => {
    expect(endNote('02:00', '04:00')).toBeUndefined();
    expect(endNote('23:00', '02:00')).toBe('Ends the next day');
    expect(endNote('02:00', '02:00')).toBe('Full 24 hours, ends the next day');
  });
  it('ruleLabel: dilim yalnız farklıysa', () => {
    expect(ruleLabel(rule({ freq: 'weekly', days: [7] }), TZ)).toBe('Every Sun 02:00-04:00');
    expect(ruleLabel(rule({ freq: 'weekly', days: [1, 3] }), 'UTC')).toBe('Every Mon, Wed 02:00-04:00 Europe/Istanbul');
    expect(ruleLabel(rule({ freq: 'weekly', days: [1, 2, 3, 4, 5, 6, 7] }), TZ)).toBe('Every day 02:00-04:00');
    expect(ruleLabel(rule({ freq: 'monthly', day: 31 }), TZ)).toBe('Monthly, day 31 02:00-04:00');
    expect(ruleLabel(rule({ freq: 'monthly', day: 'last' }), TZ)).toBe('Monthly, last day 02:00-04:00');
  });
  it('ruleDetail: süresiz kural bunu yazar', () => {
    expect(ruleDetail(rule())).toContain('no end date');
    expect(ruleDetail(rule({ until: '2027-06-30' }))).toContain('until 2027-06-30');
  });
  it('occurrenceText: kuralın dilimi, tarayıcı farklıysa yereli yanında', () => {
    const at = Date.UTC(2027, 0, 3, 20) * 1e6;
    const same = new Date(2027, 0, 3, 23), end = new Date(2027, 0, 4, 2);
    expect(occurrenceText({ startAt: same.getTime() * 1e6, endAt: end.getTime() * 1e6,
      startLocal: '2027-01-03T23:00:00+03:00', endLocal: '2027-01-04T02:00:00+03:00' }))
      .toEqual({ rule: 'Sun 03.01.2027 23:00 - 04.01.2027 02:00', viewer: undefined });
    expect(occurrenceText({ startAt: at + 6e10, endAt: at + 12e10,
      startLocal: '2027-01-09T05:01:00+03:00', endLocal: '2027-01-09T05:02:00+03:00' }).viewer).toBeTruthy();
  });
});
