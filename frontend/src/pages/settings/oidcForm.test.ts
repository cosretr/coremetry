// oidcForm.test — v0.10.1067 (OIDC Settings'ten yönetilir) saf yardımcılar.
import { describe, it, expect, vi } from 'vitest';
import {
  OIDC_CA_PEM_MAX, PERMISSION_MAX_CIDRS, tlsSkipVerifyWarning, caPemInfo, formToInput, oidcStatus, parseCidrList,
  ldapLinkInput, parsePermissionTTL, permissionNetWarnings, publicOidcSnapshot, snapshotToForm, splitList,
  trustUnverifiedEmailAllowed,
} from './oidcForm';
import type { OidcSettingsSnapshot } from '@/lib/types';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

const snap: OidcSettingsSnapshot = {
  enabled: true, issuerUrl: 'https://idp.example.test', clientId: 'coremetry',
  clientSecretStored: true, redirectUrl: 'https://apm.example.test/api/auth/oidc/callback',
  scopes: ['openid', 'email'], displayName: 'Kurumsal SSO', defaultRole: 'editor',
  allowedDomains: ['example.test', 'corp.example.test'], source: 'settings', active: true,
  permissionServiceEnabled: false, permissionServiceKeySet: false, permissionTTLSeconds: 300,
  permissionsClaim: 'permissions', roleFromClaim: false,
  permissionServiceAllowNoKey: false, permissionServiceAllowedCIDRs: [], permissionServiceTrustedProxies: [],
  tlsCACertPEM: '', tlsInsecureSkipVerify: false, trustUnverifiedEmail: false,
  usernameFallback: false, usernameClaim: 'preferred_username', usernameFallbackAllowAdmin: false,
  linkLdapByUsername: false, linkLdapByUsernameAllowAdmin: false,
};

describe('oidcForm', () => {
  it('splitList: virgül/boşluk/satır ayracı, tekrarsız', () => {
    expect(splitList(' openid, email\nprofile  email ')).toEqual(['openid', 'email', 'profile']);
    expect(splitList('')).toEqual([]);
  });

  it('snapshotToForm secret alanını HER ZAMAN boş başlatır', () => {
    const f = snapshotToForm(snap);
    expect(f.clientSecret).toBe('');
    expect(f.scopes).toBe('openid email');
    expect(f.allowedDomains).toBe('example.test, corp.example.test');
  });

  it('formToInput: boş secret gövdeye girmez (sunucu kayıtlıyı korur), dolu secret girer', () => {
    const f = snapshotToForm(snap);
    expect('clientSecret' in formToInput(f)).toBe(false);
    expect(formToInput({ ...f, clientSecret: '  yeni  ' }).clientSecret).toBe('yeni');
  });

  it('formToInput: listeler bölünür, alan adları küçük harf', () => {
    const inp = formToInput({ ...snapshotToForm(snap), allowedDomains: 'Example.TEST,  Corp.Example.Test', scopes: 'openid,email groups' });
    expect(inp.allowedDomains).toEqual(['example.test', 'corp.example.test']);
    expect(inp.scopes).toEqual(['openid', 'email', 'groups']);
  });

  it('publicOidcSnapshot: viewer görünümü boş değil, yalnız public alanlar', () => {
    const p = publicOidcSnapshot({ local: { enabled: true }, oidc: { enabled: true, displayName: 'Kurumsal SSO' } });
    expect(p).toMatchObject({ enabled: true, active: true, displayName: 'Kurumsal SSO', clientSecretStored: false, issuerUrl: '' });
  });

  it('oidcStatus: açık / bağlanamadı / kapalı', () => {
    expect(oidcStatus(snap).label).toBe('AÇIK');
    expect(oidcStatus({ ...snap, active: false }).label).toBe('BAĞLANAMADI');
    expect(oidcStatus({ ...snap, enabled: false, active: false }).label).toBe('KAPALI');
  });
});

// v0.10.1110 — yetki servisi alanları.
describe('oidcForm — yetki servisi', () => {
  it('anahtar formda HER ZAMAN boş; boşsa gövdeye girmez, doluysa kırpılıp girer', () => {
    const f = snapshotToForm({ ...snap, permissionServiceEnabled: true, permissionServiceKeySet: true });
    expect(f.permissionServiceKey).toBe('');
    expect('permissionServiceKey' in formToInput(f)).toBe(false);
    expect(formToInput({ ...f, permissionServiceKey: '  9d1f6b2e7a4c3058e1b2 ' }).permissionServiceKey).toBe('9d1f6b2e7a4c3058e1b2');
  });

  it('TTL: boş/geçersiz → 300, [60, 3600] kıskacı', () => {
    expect(parsePermissionTTL('')).toBe(300);
    expect(parsePermissionTTL('abc')).toBe(300);
    expect(parsePermissionTTL('0')).toBe(300);
    expect(parsePermissionTTL('30')).toBe(60);
    expect(parsePermissionTTL('120')).toBe(120);
    expect(parsePermissionTTL('99999')).toBe(3600);
  });

  it('claim adı boşsa permissions; roleFromClaim varsayılan KAPALI', () => {
    const inp = formToInput({ ...snapshotToForm(snap), permissionsClaim: '  ' });
    expect(inp.permissionsClaim).toBe('permissions');
    expect(inp.roleFromClaim).toBe(false);
    const p = publicOidcSnapshot({ local: { enabled: true }, oidc: { enabled: true, displayName: 'SSO' } });
    expect(p.roleFromClaim).toBe(false);
    expect(p.permissionServiceKeySet).toBe(false);
  });
});

// v0.10.1111 — anahtarsız kip + IP/CIDR izin listesi (operatör: "Anahtarsız olmaz mı").
describe('oidcForm — anahtarsız kip ve IP izin listesi', () => {
  it('parseCidrList: satır / virgül / noktalı virgül / boşluk ayracı, boşsuz ve tekrarsız', () => {
    expect(parseCidrList('203.0.113.0/24\n2001:db8::/32, 198.51.100.7;  203.0.113.0/24\n\n')).toEqual(
      ['203.0.113.0/24', '2001:db8::/32', '198.51.100.7']);
    expect(parseCidrList('  \n ')).toEqual([]);
  });

  it('snapshot → form satır başına bir giriş; form → gövde dizi', () => {
    const f = snapshotToForm({ ...snap, permissionServiceAllowNoKey: true,
      permissionServiceAllowedCIDRs: ['203.0.113.0/24', '198.51.100.7'], permissionServiceTrustedProxies: ['10.0.0.0/8'] });
    expect(f.permissionServiceAllowNoKey).toBe(true);
    expect(f.permissionServiceAllowedCIDRs).toBe('203.0.113.0/24\n198.51.100.7');
    expect(f.permissionServiceTrustedProxies).toBe('10.0.0.0/8');
    const inp = formToInput({ ...f, permissionServiceAllowedCIDRs: '203.0.113.0/24, 2001:db8::/32' });
    expect(inp.permissionServiceAllowNoKey).toBe(true);
    expect(inp.permissionServiceAllowedCIDRs).toEqual(['203.0.113.0/24', '2001:db8::/32']);
    expect(inp.permissionServiceTrustedProxies).toEqual(['10.0.0.0/8']);
    // Anahtarsız kipte boş anahtar yine gövdeye girmez.
    expect('permissionServiceKey' in inp).toBe(false);
  });

  it('uyarı: anahtarsız + izin listesi boş → görünür satır; liste doluysa yok', () => {
    const f = snapshotToForm(snap);
    expect(permissionNetWarnings(f)).toEqual([]);
    const open = permissionNetWarnings({ ...f, permissionServiceAllowNoKey: true });
    expect(open).toHaveLength(1);
    expect(open[0]).toContain('herkese açık');
    expect(permissionNetWarnings({ ...f, permissionServiceAllowNoKey: true,
      permissionServiceAllowedCIDRs: '203.0.113.0/24', permissionServiceTrustedProxies: '10.0.0.0/8' })).toEqual([]);
  });

  it('uyarı: izin listesi dolu, vekil boş → XFF okunmaz notu; 32 üstü → reddedilir notu', () => {
    const f = { ...snapshotToForm(snap), permissionServiceAllowedCIDRs: '203.0.113.0/24' };
    const w = permissionNetWarnings(f);
    expect(w).toHaveLength(1);
    expect(w[0]).toContain('X-Forwarded-For okunmaz');
    const many = Array.from({ length: PERMISSION_MAX_CIDRS + 1 }, (_, i) => `10.0.${i}.0/24`).join('\n');
    expect(permissionNetWarnings({ ...f, permissionServiceAllowedCIDRs: many, permissionServiceTrustedProxies: '10.1.0.0/16' })
      .some(x => x.includes('en çok 32'))).toBe(true);
  });

  it('publicOidcSnapshot: anahtarsız kapalı, listeler boş', () => {
    const p = publicOidcSnapshot({ local: { enabled: true }, oidc: { enabled: false } });
    expect(p.permissionServiceAllowNoKey).toBe(false);
    expect(p.permissionServiceAllowedCIDRs).toEqual([]);
    expect(p.permissionServiceTrustedProxies).toEqual([]);
  });
});

// v0.10.1112 — IdP TLS güveni (operatör: "oidc bağlantısının tls kontrolünü
// kapatma seçeneği de olsun sertifikaya takılıyor.").
describe('oidcForm — IdP TLS alanları', () => {
  const PEM = '-----BEGIN CERTIFICATE-----\nMIIBfake\n-----END CERTIFICATE-----';

  it('snapshot → form → gövde gidiş-dönüşü; PEM kırpılır, CA secret değil (aynen gelir)', () => {
    const f = snapshotToForm({ ...snap, tlsCACertPEM: PEM, tlsInsecureSkipVerify: true });
    expect(f.tlsCACertPEM).toBe(PEM);
    expect(f.tlsInsecureSkipVerify).toBe(true);
    const inp = formToInput({ ...f, tlsCACertPEM: `\n  ${PEM}\n\n` });
    expect(inp.tlsCACertPEM).toBe(PEM);
    expect(inp.tlsInsecureSkipVerify).toBe(true);
    const off = formToInput(snapshotToForm(snap));
    expect(off.tlsCACertPEM).toBe('');
    expect(off.tlsInsecureSkipVerify).toBe(false);
  });

  it('eski sunucu alanı göndermezse varsayılan: CA boş, doğrulama AÇIK', () => {
    const legacy: Partial<OidcSettingsSnapshot> = { ...snap };
    delete legacy.tlsCACertPEM;
    delete legacy.tlsInsecureSkipVerify;
    const f = snapshotToForm(legacy as OidcSettingsSnapshot);
    expect(f.tlsCACertPEM).toBe('');
    expect(f.tlsInsecureSkipVerify).toBe(false);
  });

  it('caPemInfo: boş / tek / çoklu / özel anahtar / çöp / 64 KB üstü', () => {
    expect(caPemInfo('  ')).toEqual({ certs: 0 });
    expect(caPemInfo(PEM)).toEqual({ certs: 1 });
    expect(caPemInfo(`# yorum\r\n${PEM}\r\n${PEM}`)).toEqual({ certs: 2 });
    expect(caPemInfo(`${PEM}\n-----BEGIN EC PRIVATE KEY-----\nAA\n-----END EC PRIVATE KEY-----`).error).toContain('Özel anahtar');
    expect(caPemInfo('merhaba').error).toContain('bulunamadı');
    expect(caPemInfo(PEM + 'x'.repeat(OIDC_CA_PEM_MAX)).error).toContain('64 KB');
  });

  it('uyarı metni sabit; viewer görünümü TLS alanlarını boş/kapalı çizer', () => {
    expect(tlsSkipVerifyWarning()).toBe('Ortadaki-adam saldırısına açık; mümkünse CA sertifikası ekleyin.');
    const p = publicOidcSnapshot({ local: { enabled: true }, oidc: { enabled: true, displayName: 'SSO' } });
    expect(p.tlsCACertPEM).toBe('');
    expect(p.tlsInsecureSkipVerify).toBe(false);
  });
});

// v0.10.1120 — doğrulanmamış e-postaya güven (prod: "[oidc] callback failed:
// class=email_unverified"). Bayrak YALNIZ izinli alan adı listesi doluyken gider.
describe('oidcForm — trustUnverifiedEmail', () => {
  it('snapshot → form → gövde; alan adı varken bayrak aynen gider', () => {
    const f = snapshotToForm({ ...snap, allowedDomains: ['example.test'], trustUnverifiedEmail: true });
    expect(f.trustUnverifiedEmail).toBe(true);
    expect(trustUnverifiedEmailAllowed(f)).toBe(true);
    expect(formToInput(f).trustUnverifiedEmail).toBe(true);
  });

  it('izinli alan adı listesi boş/boşluksa gövdeye false gider', () => {
    const f = snapshotToForm({ ...snap, allowedDomains: ['example.test'], trustUnverifiedEmail: true });
    expect(trustUnverifiedEmailAllowed({ allowedDomains: '@example.test' })).toBe(true);
    for (const v of ['', '  ', ' , ;', '@', '@ , @']) {
      const g = { ...f, allowedDomains: v };
      expect(trustUnverifiedEmailAllowed(g)).toBe(false);
      expect(formToInput(g).trustUnverifiedEmail).toBe(false);
    }
  });

  it('eski sunucu alanı göndermezse kapalı; viewer görünümü kapalı', () => {
    const legacy: Partial<OidcSettingsSnapshot> = { ...snap };
    delete legacy.trustUnverifiedEmail;
    expect(snapshotToForm(legacy as OidcSettingsSnapshot).trustUnverifiedEmail).toBe(false);
    const p = publicOidcSnapshot({ local: { enabled: true }, oidc: { enabled: true, displayName: 'SSO' } });
    expect(p.trustUnverifiedEmail).toBe(false);
  });
});

// v0.10.1403 (operatör: "LDAP'ı bir süre sonra hiç kullanmayacağım, sadece
// merkezi login Keycloak üzerinden olacak") — LDAP hesabını kullanıcı adıyla
// SSO'ya bağlama yalnız güven anahtarı gerçekten giderken; admin alt seçeneği
// yalnız bağlamayla.
describe('oidcForm — linkLdapByUsername', () => {
  const on = { ...snap, allowedDomains: ['corp.example.test'], trustUnverifiedEmail: true,
    linkLdapByUsername: true, linkLdapByUsernameAllowAdmin: true };

  it('snapshot → form → gövde: açıkken iki bayrak aynen gider', () => {
    const f = snapshotToForm(on);
    expect(f.linkLdapByUsername).toBe(true);
    expect(f.linkLdapByUsernameAllowAdmin).toBe(true);
    expect(formToInput(f)).toMatchObject({ trustUnverifiedEmail: true, linkLdapByUsername: true, linkLdapByUsernameAllowAdmin: true });
  });

  it('güven kapalı ya da alan adı boşsa ikisi de false; bağlama kapalıysa admin false', () => {
    const f = snapshotToForm(on);
    expect(ldapLinkInput({ ...f, trustUnverifiedEmail: false })).toEqual({ linkLdapByUsername: false, linkLdapByUsernameAllowAdmin: false });
    expect(formToInput({ ...f, allowedDomains: '' })).toMatchObject({ linkLdapByUsername: false, linkLdapByUsernameAllowAdmin: false });
    expect(ldapLinkInput({ ...f, linkLdapByUsername: false })).toEqual({ linkLdapByUsername: false, linkLdapByUsernameAllowAdmin: false });
    expect(ldapLinkInput({ ...f, linkLdapByUsernameAllowAdmin: false })).toEqual({ linkLdapByUsername: true, linkLdapByUsernameAllowAdmin: false });
  });

  it('eski sunucu alanı göndermezse kapalı; viewer görünümü kapalı', () => {
    const legacy: Partial<OidcSettingsSnapshot> = { ...on };
    delete legacy.linkLdapByUsername;
    delete legacy.linkLdapByUsernameAllowAdmin;
    const g = snapshotToForm(legacy as OidcSettingsSnapshot);
    expect(g.linkLdapByUsername).toBe(false);
    expect(formToInput(g)).toMatchObject({ linkLdapByUsername: false, linkLdapByUsernameAllowAdmin: false });
    const p = publicOidcSnapshot({ local: { enabled: true }, oidc: { enabled: true, displayName: 'SSO' } });
    expect(p.linkLdapByUsername).toBe(false);
    expect(p.linkLdapByUsernameAllowAdmin).toBe(false);
  });
});
