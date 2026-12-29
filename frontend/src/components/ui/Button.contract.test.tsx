// @vitest-environment jsdom
//
// Button.contract.test.tsx — v0.9.880 (tutarlılık denetimi Dalga 2, T2).
//
// NEDEN ŞİMDİ: Dalga 2, ~33 dosyada ~60 çıplak `<button>`u bu atoma
// taşıyor. Taşımadan önceki taban gerçek şuydu — depoda 181 test dosyası
// var ve **Button'un tek testi yok**; butonun sınıfını, tipini ya da
// disabled davranışını doğrulayan hiçbir şey yok. Yani dalga, otomatik
// güvenlik ağı SIFIRken başlayacaktı.
//
// `tsc` bu dalganın gerçek hatalarının HİÇBİRİNİ yakalamaz. Üçü de tip
// açısından kusursuz kod üretir:
//   • `<button type="submit">` → `<Button>` yazıldığında atomun varsayılanı
//     `type="button"` olduğu için submit SESSİZCE kaybolur ve form Enter'a
//     ölü kalır. (Depodaki tek çıplak submit: PublicStatus abone formu.)
//   • variant/size → sınıf eşlemesi kayarsa buton görsel olarak başka bir
//     şeye dönüşür; hiçbir test kızarmaz.
//   • çağıranın `className`'i atomunkini EZERSE (birleştirmek yerine)
//     `.sec`/`.sm` düşer — yine sessiz.
//
// Bu dosya sözleşmeyi çiviliyor, dalganın 33 dosyasını değil: tek atom,
// bütün göç. Kapsam dürüstçe: DOM sözleşmesi test ediliyor, GÖRÜNÜM değil —
// sınıfların CSS'te ne yaptığını jsdom söyleyemez (globals.css yüklenmiyor).

import { describe, it, expect, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import type { ReactNode } from 'react';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { Button } from './Button';

let host: HTMLDivElement | null = null;
let root: Root | null = null;

function render(node: ReactNode): HTMLElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(node); });
  return host;
}

afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
});

const btn = (el: HTMLElement) => el.querySelector('button')!;

describe('Button — type attribute', () => {
  // R1. Bir formun içindeki çıplak `<button>` HTML'de VARSAYILAN OLARAK
  // submit'tir; atomun varsayılanı ise `button`. Mekanik bir taşımada bu
  // fark, formun Enter'a ve tıka ölü kalması demektir.
  it('defaults to type="button", not the HTML submit default', () => {
    expect(btn(render(<Button variant="primary">Go</Button>)).type).toBe('button');
  });

  it('honours an explicit type="submit" (the form path must stay reachable)', () => {
    expect(btn(render(<Button variant="primary" type="submit">Subscribe</Button>)).type).toBe('submit');
  });

  it('a submit Button inside a form actually submits it', () => {
    let submitted = 0;
    const el = render(
      <form onSubmit={e => { e.preventDefault(); submitted++; }}>
        <Button variant="primary" type="submit">Subscribe</Button>
      </form>,
    );
    act(() => { btn(el).click(); });
    expect(submitted).toBe(1);
  });

  it('a default Button inside a form does NOT submit it', () => {
    let submitted = 0;
    const el = render(
      <form onSubmit={e => { e.preventDefault(); submitted++; }}>
        <Button variant="primary">Cancel</Button>
      </form>,
    );
    act(() => { btn(el).click(); });
    expect(submitted).toBe(0);
  });
});

describe('Button — variant/size class mapping', () => {
  // Eşleme globals.css'in BUGÜNKÜ kurallarına bağlı: primary ve md
  // sınıfsızdır (element-seviyesi `button` kuralı onları boyar), geri
  // kalanı tek kelimelik değiştirici basar.
  const cls = (node: ReactNode) => btn(render(node)).className;

  it('primary + md emit no class at all (the element-level rule paints them)', () => {
    expect(cls(<Button variant="primary">x</Button>)).toBe('');
  });

  // ── M3 (v0.9.1005) — `variant` ZORUNLU, sözleşme değişti ───────────
  //
  // Eskiden burada "varsayılan primary" iddiası vardı ve o iddia
  // KUSURUN KENDİSİYDİ: ağırlık beyan edilmediğinde en gürültülü
  // seçenek düşüyordu, üstelik kaynağa bakan yazar bunu göremiyordu
  // (`<Button>Preview diff</Button>` ihlal gibi GÖRÜNMÜYOR). Ölçüm:
  // 426 çağrının 49'u örtük dolu accent'ti.
  //
  // Kapı TİP DÜZEYİNDE ve İKİ YÖNLÜ: aşağıdaki `@ts-expect-error`
  // bugün bir hatayı bastırıyor. Biri varsayılanı geri koyarsa satır
  // derlenir, bastırılacak hata kalmaz ve tsc bu kez "unused
  // '@ts-expect-error' directive" diye KENDİSİ kırılır. Yani kapı
  // yalnız ihlali değil, kuralın KALDIRILMASINI da yakalıyor —
  // statik taramanın yapamadığı şey bu.
  it('variant ZORUNLU — atlamak bir DERLEME hatası', () => {
    const omitted = (
      // @ts-expect-error variant zorunlu; bu satır derlenirse varsayılan geri gelmiştir
      <Button>x</Button>
    );
    // Çalışma anı davranışı da yoklanıyor: JS tarafından (tip kapısı
    // olmayan bir çağrı) varyantsız gelinirse sınıf listesi sessizce
    // boş kalır — yani eski primary görünümü. Bu bir KAZA değil,
    // bilinçli yumuşak iniş; tip kapısı zaten önde duruyor.
    expect(cls(omitted)).toBe('');
  });

  it.each([
    ['secondary', 'sec'],
    ['danger', 'danger'],
    ['ghost', 'ghost'],
    ['accent', 'accent'],
    ['ghost-danger', 'ghost-danger'],
  ] as const)('variant=%s → .%s', (variant, expected) => {
    expect(cls(<Button variant={variant}>x</Button>).split(' ')).toContain(expected);
  });

  it.each([['xs', 'xs'], ['sm', 'sm'], ['lg', 'lg']] as const)('size=%s → .%s', (size, expected) => {
    expect(cls(<Button variant="primary" size={size}>x</Button>).split(' ')).toContain(expected);
  });

  // v0.9.884. `ghost-danger` tek bir sınıf TOKEN'ı — `.danger`ın soluk bir
  // kardeşi değil. Eğer `'ghost danger'` diye İKİ token basılsaydı, dolu
  // kırmızı `button.danger` kuralı devreye girer ve "sessiz yıkıcı"nın bütün
  // anlamı kaybolurdu. Ayrım tam da bu yüzden yoklanıyor.
  it('ghost-danger does NOT also emit the solid .danger class', () => {
    expect(cls(<Button variant="ghost-danger">x</Button>).split(' ')).not.toContain('danger');
  });

  it('variant and size compose (secondary + sm keeps both)', () => {
    const c = cls(<Button variant="secondary" size="sm">x</Button>).split(' ');
    expect(c).toContain('sec');
    expect(c).toContain('sm');
  });

  // Göçlerin yarısı çağıranın mevcut `className`'ini korumak zorunda
  // (`.trp-btn`, `.live-on`, yerleşim yardımcıları). Ezme = sessiz kayıp.
  it('a caller className MERGES with the atom classes, never replaces them', () => {
    const c = cls(<Button variant="secondary" size="sm" className="trp-btn">x</Button>).split(' ');
    expect(c).toEqual(expect.arrayContaining(['sec', 'sm', 'trp-btn']));
  });

  it('a caller className survives on a primary md button', () => {
    expect(cls(<Button variant="primary" className="mine">x</Button>)).toBe('mine');
  });
});

describe('Button — loading / disabled', () => {
  // R9 + T4. `loading` bir DAVRANIŞ değişikliği: çift-tık koruması. Dalga
  // 2'nin W2.2 dilimi tam da bunun için var — ProblemDetail'in Resolve/
  // Acknowledge butonlarında bugün hiçbir koruma yok, ikinci tık ikinci
  // PUT + ikinci audit girdisi üretiyor.
  it('loading disables the button', () => {
    expect(btn(render(<Button variant="primary" loading>Save</Button>)).disabled).toBe(true);
  });

  it('loading sets aria-busy for screen readers', () => {
    expect(btn(render(<Button variant="primary" loading>Save</Button>)).getAttribute('aria-busy')).toBe('true');
  });

  it('an idle button carries no aria-busy attribute at all', () => {
    expect(btn(render(<Button variant="primary">Save</Button>)).hasAttribute('aria-busy')).toBe(false);
  });

  it('a loading button swallows clicks (the double-submit guard)', () => {
    let clicks = 0;
    const el = render(<Button variant="primary" loading onClick={() => clicks++}>Save</Button>);
    act(() => { btn(el).click(); });
    expect(clicks).toBe(0);
  });

  it('disabled swallows clicks even without loading', () => {
    let clicks = 0;
    const el = render(<Button variant="primary" disabled onClick={() => clicks++}>Save</Button>);
    act(() => { btn(el).click(); });
    expect(clicks).toBe(0);
  });

  it('an enabled button forwards clicks', () => {
    let clicks = 0;
    const el = render(<Button variant="primary" onClick={() => clicks++}>Save</Button>);
    act(() => { btn(el).click(); });
    expect(clicks).toBe(1);
  });

  it('the label stays readable while loading (spinner is additive)', () => {
    expect(btn(render(<Button variant="primary" loading>Save</Button>)).textContent).toContain('Save');
  });

  // v0.9.884 (R7). Gösterge statik `…`ten `.spinner.sm`e geçti. Bu, KOD
  // DÜZENLENMEDEN ~15 mevcut çağrı sitesinin görünümünü değiştiren bir
  // karar; sözleşmeyi burada çiviliyoruz ki geri kayması sessiz olmasın.
  it('the loading indicator is the sized spinner, not a text glyph', () => {
    const b = btn(render(<Button variant="primary" loading>Save</Button>));
    const spinner = b.querySelector('.spinner');
    expect(spinner).not.toBeNull();
    expect(spinner!.className).toContain('sm');
    expect(b.textContent).not.toContain('…');
  });

  it('the spinner is hidden from screen readers (aria-busy already says it)', () => {
    const spinner = btn(render(<Button variant="primary" loading>Save</Button>)).querySelector('.spinner')!;
    expect(spinner.getAttribute('aria-hidden')).toBe('true');
  });
});

// ── v0.10.919 — yüklenirken GENİŞLİK KORUNUR ───────────────────────────
// Eskiden yükleme dalı `[spinner][etiket]` basıyordu: ikonsuz buton istek
// anında 18px büyüyor, ikonlu olanın sağ ikonu düşüyordu. Artık etiket
// (ikonlarıyla) yerinde kalır, spinner ÜSTÜNE biner. jsdom genişlik
// ölçemez — sözleşme DOM şekli + CSS kuralı olarak çivili.
describe('Button — loading genişlik koruması (v0.10.919)', () => {
  it('yüklenirken etiket sarmalayıcısı ve ikonlar yerinde kalır', () => {
    const b = btn(render(
      <Button variant="primary" loading leftIcon={<i>L</i>} rightIcon={<i>R</i>}>Mid</Button>));
    expect(b.firstElementChild?.className).toBe('row gap-2');
    expect(b.firstElementChild?.textContent).toBe('LMidR');
  });

  it('spinner etiketin KARDEŞİ (içinde değil) ve button is-loading taşır', () => {
    const b = btn(render(<Button variant="secondary" loading>Save</Button>));
    expect(b.classList.contains('is-loading')).toBe(true);
    expect(b.querySelector(':scope > .spinner')).not.toBeNull();
    expect(b.querySelector('.row .spinner')).toBeNull();
  });

  it('boşta is-loading ve spinner yok', () => {
    const b = btn(render(<Button variant="secondary">Save</Button>));
    expect(b.classList.contains('is-loading')).toBe(false);
    expect(b.querySelector('.spinner')).toBeNull();
  });

  it('CSS: etiket opacity ile gizlenir (visibility DEĞİL — erişilebilir ad kalır), spinner ortalanır', () => {
    // v0.10.1611 — öğe kuralları `:where(:not([data-slot]))` korumasını taşır
    // (özgüllük 0, shadcn öğelerini dışlar; tokens.pin çiviliyor) — burada
    // korumasız taban seçiciyle okunur.
    const css = readFileSync(resolve(__dirname, '..', '..', 'styles', 'globals.css'), 'utf8').split(':where(:not([data-slot]))').join('');
    expect(css).toMatch(/button\.is-loading \{ position: relative; \}/);
    const label = /button\.is-loading > \.row \{([^}]*)\}/.exec(css);
    expect(label?.[1]).toMatch(/opacity: 0/);
    expect(label?.[1]).not.toMatch(/visibility/);
    expect(css).toMatch(/button\.is-loading > \.spinner \{[^}]*position: absolute;[^}]*inset: 0;[^}]*margin: auto/);
  });
});

describe('Button — icons and passthrough', () => {
  // R2. Atom children'ı `<span className="row gap-2">` ile SARAR. Göç
  // edilen bazı siteler bu sarmalayıcıya duyarlı (flex:1 span, ::before
  // taşıyan sınıflar) — sarmalayıcının varlığı sözleşmenin parçası.
  it('wraps children in the row/gap layout span', () => {
    const inner = btn(render(<Button variant="primary">x</Button>)).firstElementChild;
    expect(inner?.className).toBe('row gap-2');
  });

  it('renders leftIcon before and rightIcon after the label', () => {
    const el = render(<Button variant="primary" leftIcon={<i>L</i>} rightIcon={<i>R</i>}>Mid</Button>);
    expect(btn(el).textContent).toBe('LMidR');
  });

  it('forwards arbitrary button attributes (title, aria-label, data-*)', () => {
    const b = btn(render(
      <Button variant="primary" title="tip" aria-label="Zoom out" data-testid="z">x</Button>,
    ));
    expect(b.getAttribute('title')).toBe('tip');
    expect(b.getAttribute('aria-label')).toBe('Zoom out');
    expect(b.getAttribute('data-testid')).toBe('z');
  });
});

// ── MB3 (v0.9.925) — yüklenen buton SOLMAZ ─────────────────────────────
// Atom `loading` iken `disabled` de basıyor (tıkı yutmak için). Element
// seviyesindeki `button:disabled { opacity: .4 }` bu yüzden spinner'ı
// %40 opaklıkta çiziyordu: tam da "çalışıyorum" demesi gereken anda
// gösterge en zor görüleni oluyordu. `aria-busy` "kullanılamaz" ile
// "şu an çalışıyor"u ayıran tek işaret; ikisi aynı görünmemeli.
describe('MB3 — loading görünürlüğü', () => {
  it('aria-busy istisnası CSS\'te tanımlı', () => {
    const css = readFileSync(
      resolve(__dirname, '..', '..', 'styles', 'globals.css'), 'utf8').split(':where(:not([data-slot]))').join(''); // v0.10.1611 data-slot koruması
    const SEL = 'button[aria-busy=' + '"true"]:disabled';
    const m = new RegExp(`${SEL.replace(/[[\]]/g, m => '\\' + m)}\\s*\\{[^}]*opacity:\\s*1`).exec(css);
    expect(m, 'yüklenen buton hâlâ %40 opaklıkta soluyor').not.toBeNull();
  });

  it('taban solma kuralı hâlâ var (istisna hâlâ gerekli)', () => {
    const css = readFileSync(
      resolve(__dirname, '..', '..', 'styles', 'globals.css'), 'utf8').split(':where(:not([data-slot]))').join(''); // v0.10.1611 data-slot koruması
    expect(css.includes('button:disabled { opacity: .4;')).toBe(true);
  });
});

// ── K3 (v0.10.1318) — açık/kapalı DURUM `active`, birincil dolgu değil ────
// Logs "With trace" / "Live tail" ve problem kararı düğmeleri açıkken
// `variant="primary"` oluyordu: "durum" ile "asıl eylem" aynı dolu maviyle
// söyleniyor, yanındaki gerçek birincil (Search) ikinciye düşüyordu. Atom
// artık durumu ayrı taşıyor: `active` → `.is-active` (ikincilin tint'i) +
// `aria-pressed`.
describe('K3 — active (v0.10.1318)', () => {
  it('active → is-active + aria-pressed="true"', () => {
    const b = btn(render(<Button variant="secondary" active>On</Button>));
    expect(b.classList.contains('is-active')).toBe(true);
    expect(b.getAttribute('aria-pressed')).toBe('true');
  });

  it('active={false} → sınıf yok, aria-pressed="false" (hâlâ bir anahtar)', () => {
    const b = btn(render(<Button variant="secondary" active={false}>Off</Button>));
    expect(b.classList.contains('is-active')).toBe(false);
    expect(b.getAttribute('aria-pressed')).toBe('false');
  });

  it('active verilmezse aria-pressed hiç basılmaz (anahtar değil)', () => {
    const b = btn(render(<Button variant="secondary">Plain</Button>));
    expect(b.hasAttribute('aria-pressed')).toBe(false);
    expect(b.classList.contains('is-active')).toBe(false);
  });

  it('sec/sm ve çağıranın className\'i ile birleşir', () => {
    const b = btn(render(
      <Button variant="secondary" size="sm" active className="live-on">Live</Button>,
    ));
    for (const c of ['sec', 'sm', 'is-active', 'live-on']) expect(b.classList.contains(c), c).toBe(true);
    // Çağıranın sınıfı sonda kalır (mevcut sıra korunur).
    expect(b.className.split(' ').at(-1)).toBe('live-on');
  });

  it('ghost ile de çalışır', () => {
    const b = btn(render(<Button variant="ghost" active>G</Button>));
    expect(b.className).toBe('ghost is-active');
  });

  it('çağıranın açık aria-pressed\'i kazanır ({...rest} sonra yayılır)', () => {
    const b = btn(render(<Button variant="secondary" active aria-pressed="mixed">M</Button>));
    expect(b.getAttribute('aria-pressed')).toBe('mixed');
  });

  it('CSS: button.sec.is-active DOLU birincil (v0.10.1950 Öneri B; shadcn aria-pressed ile aynı)', () => {
    const css = readFileSync(
      resolve(__dirname, '..', '..', 'styles', 'globals.css'), 'utf8')
      .replace(/\/\*[\s\S]*?\*\//g, '');
    const rule = [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)]
      .find(m => m[1].split(',').map(s => s.trim()).includes('button.sec.is-active'));
    expect(rule, 'button.sec.is-active kuralı yok').toBeDefined();
    const body = rule![2];
    expect(body).toMatch(/background:\s*var\(--accent\)/);
    expect(body).toMatch(/color:\s*var\(--on-accent\)/);
    // Kenar katmansız ortak kuralda (sadeControls.css): basılı nötr dolgu + --border-strong.
    const skin = readFileSync(resolve(__dirname, '..', '..', 'styles', 'sadeControls.css'), 'utf8');
    expect(skin).toMatch(/:is\(button\.sec, button\.ghost\)\.is-active \{[^}]*border-color: var\(--border-strong\)/);
    // Seçili + disabled solmaz; yüklenen buton kendi kuralında.
    expect(css).toMatch(/button\.is-active:disabled:not\(\[aria-busy="true"\]\)\s*\{[^}]*opacity:\s*1/);
  });
});
