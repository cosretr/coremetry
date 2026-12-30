// copilotLauncherProp.test.ts — v0.10.732 (operatör: "Kiosk modunda da
// Explain trace yapılabilsin"). CopilotChat `launcher={false}`: FAB, nudge
// ve kritik-problem poll'u YOK; yalnız ?ai= öznesiyle açılan çekmece.
// Varsayılan (kabuk) davranış aynen.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const cc = readFileSync(resolve(__dirname, 'CopilotChat.tsx'), 'utf8');

describe('CopilotChat launcher kipi (v0.10.732)', () => {
  it('prop varsayılanı true; FAB launcher\'a bağlı; poll launcher kapalıyken atılmaz', () => {
    // v0.10.1125 — /cosre `variant="page"` FAB'ı da kapatır (launcher = prop && !isPage).
    // v0.10.1599 — + defaultOpen (kabuk kapısı FAB tıklamasıyla ilk yüklemede açık başlatır).
    expect(cc).toContain("export function CopilotChat({ launcher: launcherProp = true, variant = 'drawer', defaultOpen = false }");
    expect(cc).toContain('const launcher = launcherProp && !isPage;');
    // 2026-12-30 — soru FAB üstünde değil, trace başlığında (CoSRE düğmesinin yanında).
    expect(cc).not.toContain('TraceExplainNudge');
    expect(cc).toContain('{launcher && !drawerOpen && (');
    expect(cc).toContain("useOpenCriticalCount({ enabled: enabled === true && launcher })");
  });
  // v0.10.1407 — özne kipi silindi: ?ai= niyeti çekmeceyi setOpen(true) ile açar
  // (sohbet turu); launcher'dan bağımsız (kiosk ✨ yine çalışır).
  it('çekmece launcher\'dan bağımsız: ?ai= niyeti çekmeceyi açar', () => {
    expect(cc).toContain('const drawerOpen = open;');
    expect(cc).toContain('{drawerOpen && (');
    const eff = cc.slice(cc.indexOf('const explainAskSentRef'), cc.indexOf('const prefillRef'));
    expect(eff).toContain('setOpen(true);');
    expect(eff).not.toContain('launcher');
  });
});
