// queueProblems — 2026-12-19 (Messaging tur 4, M5): /messaging listesinin
// Problem kolonunun saf çekirdeği. Kaynak GET /api/messaging/problems
// (Go internal/api/messaging_problems.go): kuyruk öznesi kimliği
// (chstore.QueueSubjectID: `queue:<küçük harf system>@<destination>`) → açık
// problem özeti.
//
// Eşleme YALNIZ kimliğin kodladığıyla: system (küçük harf) + destination,
// birebir. Ad benzetmesi yok (Kafka lag öznesinin topic'i metrik etiketinden
// geldiği için "orders_created" yazımı "orders.created" satırına BAĞLANMAZ).
// Kimlik CLUSTER TAŞIMAZ: aynı system + destination'lı her satır aynı
// problemi gösterir; ipucu bunu söyler, cluster tahmin edilmez.

import type { MsgProblemSummary } from '@/lib/types';

/** Go chstore.QueueSubjectID ikizi: system küçük harf + kırpılmış, destination kırpılmış; biri boşsa ''. */
export function queueSubjectId(system: string, destination: string): string {
  const sys = system.trim().toLowerCase();
  const dest = destination.trim();
  return sys && dest ? `queue:${sys}@${dest}` : '';
}

export interface QueueRowProblems {
  open: number;
  topSeverity: MsgProblemSummary['topSeverity'];
  href: string;
  /** Bağlantı listeyi değil yalnız en ağır problemi açar (çok problem, özneyle süzülemez). */
  topOnly: boolean;
}

/** Bir problem kimliğinin çekmece adresi (Problems sayfası, ?problem=). */
export function problemHref(id: string): string {
  return `/problems?problem=${encodeURIComponent(id)}`;
}

/** Özneyle süzülmüş Problems listesi (Inbox ?service=, yalnız problem türü; ortam kapsamı yok çünkü özne ortamsız). */
export function subjectProblemsHref(subjectId: string): string {
  return `/inbox?service=${encodeURIComponent(subjectId)}&kind=problem&env=`;
}

/** Satırın açık problem özeti ya da undefined (problem yok / okuma yok → sessiz tire). */
export function queueRowProblems(
  row: { system: string; destination?: string },
  subjects: Record<string, MsgProblemSummary> | null | undefined,
): QueueRowProblems | undefined {
  if (!subjects) return undefined;
  const id = queueSubjectId(row.system, row.destination ?? '');
  const s = id ? subjects[id] : undefined;
  if (!s || s.open <= 0) return undefined;
  if (s.open === 1 && s.problemId) return { open: 1, topSeverity: s.topSeverity, href: problemHref(s.problemId), topOnly: false };
  if (s.subjectOwned) return { open: s.open, topSeverity: s.topSeverity, href: subjectProblemsHref(id), topOnly: false };
  return { open: s.open, topSeverity: s.topSeverity, href: problemHref(s.problemId), topOnly: true };
}
