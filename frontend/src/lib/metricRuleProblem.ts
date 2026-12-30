// metricRuleProblem — metrik kuralının Problem açıklaması, SAF.
// Sunucu cümleyi Türkçe saklar (internal/evaluator/vm_rule.go describeVMRule;
// biçimi orada TestDescribeVMRule, burada metricRuleProblem.test.ts sabitler);
// İngilizce arayüz kalıbı katalogdan çizer. Ad, etiket ve değerler olduğu gibi.
import { t, tf, type Lang } from './i18n';

const ID_PREFIX = 'vmrule:'; // chstore VMRuleProblemID
const AGG: Record<string, string> = {
  ortalama: 'avg', toplam: 'sum', 'en yüksek': 'max', 'en düşük': 'min', 'saniyelik artış': 'rate',
};
const SENTENCE = /^([\s\S]*) — (\S[^\n]*?) \((ortalama|toplam|en yüksek|en düşük|saniyelik artış)\) (\S+), eşik (\S+) (\S+), (\d+) sn pencere/;

/** Açıklama, arayüz dilinde; başka kuralın ya da tanınmayan metin aynen döner. */
export function problemDescription(p: { id: string; description?: string }, lang: Lang): string {
  const text = p.description ?? '';
  const m = lang !== 'tr' && p.id.startsWith(ID_PREFIX) ? SENTENCE.exec(text) : null;
  if (!m) return text;
  const [whole, name, metric, agg, v, cmp, th, w] = m;
  let tail = text.slice(whole.length);
  const put = (key: string) => { tail = tail.replace(` · ${t(key, 'tr')}`, () => ` · ${t(key, lang)}`); };
  if (tail.startsWith(` · ${t('alertsP.m.desc.filter', 'tr')}`)) put('alertsP.m.desc.filter');
  put('alertsP.m.desc.noData');
  put('alertsP.m.desc.cluster');
  put('alertsP.m.desc.gone');
  put('alertsP.m.desc.changed');
  return tf('alertsP.m.desc', lang, { name, metric, agg: t(`alertsP.m.agg.${AGG[agg]}`, lang).toLowerCase(), v, cmp, th, w }) + tail;
}
