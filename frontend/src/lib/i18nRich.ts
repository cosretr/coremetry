import { Fragment, createElement, type ReactNode } from 'react';
import { uiT } from './i18n';

// uiRich — içinde biçimli parça (kalın sayı, bağlantı, kod) olan cümle tek
// anahtarda kalır: `{a}` yerine verilen düğüm konur. Parça parça çevirmek
// Türkçede söz dizimini bozuyordu.
export function uiRich(key: string, nodes: Record<string, ReactNode>): ReactNode {
  const parts = uiT(key).split(/(\{\w+\})/);
  return parts.map((p, i) => {
    const m = /^\{(\w+)\}$/.exec(p);
    return m && m[1] in nodes ? createElement(Fragment, { key: i }, nodes[m[1]]) : p;
  });
}
