// queueProblems.test.ts — 2026-12-19 (Messaging tur 4, M5): kuyruk öznesi → satır eşlemesi ve bağlantı.
import { describe, it, expect } from 'vitest';
import { queueSubjectId, queueRowProblems, problemHref, subjectProblemsHref } from './queueProblems';
import type { MsgProblemSummary } from '@/lib/types';

const sum = (o: Partial<MsgProblemSummary>): MsgProblemSummary => ({ open: 1, topSeverity: 'warning', problemId: 'p-1', subjectOwned: true, ...o });

describe('queueSubjectId (Go chstore.QueueSubjectID ikizi)', () => {
  it('system küçük harf + kırpılmış, destination kırpılmış; boş bileşen → ""', () => {
    expect(queueSubjectId(' Kafka ', ' orders.created ')).toBe('queue:kafka@orders.created');
    expect(queueSubjectId('', 'x')).toBe('');
    expect(queueSubjectId('kafka', ' ')).toBe('');
  });
});

describe('queueRowProblems', () => {
  const sid = 'queue:kafka@orders.created';
  it('okuma yok / problem yok → undefined (sessiz tire)', () => {
    expect(queueRowProblems({ system: 'kafka', destination: 'orders.created' }, undefined)).toBeUndefined();
    expect(queueRowProblems({ system: 'kafka', destination: 'orders.created' }, {})).toBeUndefined();
  });
  it('yalnız kimlik eşitliği: nokta / alt çizgi yazımı birbirine bağlanmaz; cluster eşlemeye girmez', () => {
    const subjects = { [sid]: sum({}) };
    expect(queueRowProblems({ system: 'kafka', destination: 'orders_created' }, subjects)).toBeUndefined();
    expect(queueRowProblems({ system: 'KAFKA', destination: 'orders.created' }, subjects)?.open).toBe(1);
  });
  it('tek problem → çekmecesi; çok problem + özne sahipli → özneyle süzülmüş liste; değilse en ağır problem', () => {
    expect(queueRowProblems({ system: 'kafka', destination: 'orders.created' }, { [sid]: sum({}) }))
      .toEqual({ open: 1, topSeverity: 'warning', href: problemHref('p-1'), topOnly: false });
    expect(queueRowProblems({ system: 'kafka', destination: 'orders.created' }, { [sid]: sum({ open: 3, topSeverity: 'critical' }) }))
      .toEqual({ open: 3, topSeverity: 'critical', href: subjectProblemsHref(sid), topOnly: false });
    expect(queueRowProblems({ system: 'kafka', destination: 'orders.created' }, { [sid]: sum({ open: 2, subjectOwned: false, problemId: 'p-9' }) }))
      .toEqual({ open: 2, topSeverity: 'warning', href: problemHref('p-9'), topOnly: true });
  });
  it('adresler kodlanır', () => {
    expect(problemHref('a b')).toBe('/problems?problem=a%20b');
    expect(subjectProblemsHref(sid)).toBe('/inbox?service=queue%3Akafka%40orders.created&kind=problem&env=');
  });
});
