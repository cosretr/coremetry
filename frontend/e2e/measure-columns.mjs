// measure-columns — liste şablonu kolon ölçümü (FAZ 1 geçici betiğinin repo hâli, FAZ 3).
// Bir liste sayfasında, verilen genişlik × tema × yoğunluk için ilk tabloyu ölçer:
// görünen başlıklar ve px genişlikleri, "+N" tetiği, yatay kaydırma, tablo yazı boyu,
// ortadan/sondan kırpılan hücre sayısı (cellsTruncated) ve sayı hücresinde metin
// taşması (cellsTextClipped — kırpılmaz türlerde 0 olmalı). Ekran görüntüsü almaz
// (o iş scripts/dev-shot.sh). Çıktı: satır başına bir JSON.
//
//   SHOT_PW_CORE=<playwright-core yolu> SHOT_JAR=<çerez dosyası> \
//   BASE=http://localhost:4900 PAGE='/services?range=1h' \
//   WIDTHS=1280,1440,1920,2560,390 THEMES=redhat,dark DENSITIES=comfortable \
//   node frontend/e2e/measure-columns.mjs
import fs from 'node:fs';
import { createRequire } from 'node:module';

const env = process.env;
const require = createRequire(import.meta.url);
const { chromium } = require(env.SHOT_PW_CORE || 'playwright-core');
const BASE = env.BASE || 'http://localhost:8088';
const PAGE = env.PAGE || '/services?range=1h';
const list = (v, d) => (v || d).split(',').map(s => s.trim()).filter(Boolean);
const WIDTHS = list(env.WIDTHS, '1280,1440,1920,2560,390').map(Number);
const THEMES = list(env.THEMES, 'redhat,dark');
const DENSITIES = list(env.DENSITIES, 'comfortable');

function readJar(file) {
  if (!file || !fs.existsSync(file)) return [];
  const out = [];
  for (let l of fs.readFileSync(file, 'utf8').split('\n')) {
    let httpOnly = false;
    if (l.startsWith('#HttpOnly_')) { httpOnly = true; l = l.slice(10); }
    if (!l || l.startsWith('#')) continue;
    const f = l.split('\t');
    if (f.length < 7) continue;
    const c = { name: f[5], value: f[6], domain: f[0].replace(/^\./, ''), path: f[2], httpOnly, secure: f[3] === 'TRUE', sameSite: 'Lax' };
    if (Number(f[4]) > 0) c.expires = Number(f[4]);
    out.push(c);
  }
  return out;
}

const browser = await chromium.launch({ headless: true });
for (const density of DENSITIES) for (const w of WIDTHS) for (const theme of THEMES) {
  const ctx = await browser.newContext({ viewport: { width: w, height: 900 } });
  await ctx.addCookies(readJar(env.SHOT_JAR).map(c => ({ ...c, domain: new URL(BASE).hostname })));
  await ctx.addInitScript(([t, d]) => {
    localStorage.setItem('coremetry-theme', t);
    localStorage.setItem('coremetry-density', d);
    document.documentElement.setAttribute('data-density', d);
  }, [theme, density]);
  const page = await ctx.newPage();
  const errors = [];
  page.on('console', m => { if (m.type() === 'error') errors.push(m.text().slice(0, 120)); });
  await page.goto(BASE + PAGE, { waitUntil: 'networkidle', timeout: 30000 }).catch(() => {});
  await page.waitForTimeout(1200);
  const r = await page.evaluate(() => {
    const t = document.querySelector('table.dt') || document.querySelector('table');
    if (!t) return { err: 'no table' };
    const ths = [...t.querySelectorAll('thead th')];
    const cols = ths.map(th => [th.textContent.replace(/[↕▲▼⋯]|\+\d+\s*(sütun|columns?)/gi, '').trim(), Math.round(th.getBoundingClientRect().width)]);
    const rows = [...t.querySelectorAll('tbody tr[data-row-idx]')];
    let truncated = 0;
    const clipped = {};
    for (const tr of rows) {
      [...tr.children].forEach((td, i) => {
        if (getComputedStyle(td).display === 'none') return;
        const head = td.querySelector('.mid-ellipsis__head');
        if (head && head.scrollWidth > head.clientWidth + 1) truncated += 1;
        else if (td.classList.contains('num') && td.scrollWidth > td.clientWidth + 1) {
          const k = cols[i]?.[0] ?? String(i);
          clipped[k] = (clipped[k] || 0) + 1;
        }
      });
    }
    let hscroll = false;
    for (let e = t.parentElement; e; e = e.parentElement) {
      if (e.scrollWidth > e.clientWidth + 1 && /auto|scroll/.test(getComputedStyle(e).overflowX)) { hscroll = true; break; }
    }
    const more = [...t.querySelectorAll('thead .dt-hidden-cols')].map(b => b.textContent.trim());
    const td = t.querySelector('tbody td');
    return {
      cols, more, hscroll, rows: rows.length, tableW: Math.round(t.getBoundingClientRect().width),
      font: getComputedStyle(td || t).fontSize, headFont: ths[0] ? getComputedStyle(ths[0]).fontSize : null,
      cellsTruncated: truncated, cellsTextClipped: clipped,
      docOverflow: document.documentElement.scrollWidth > innerWidth,
    };
  });
  console.log(JSON.stringify({ w, theme, density, ...r, consoleErrors: errors }));
  await ctx.close();
}
await browser.close();
