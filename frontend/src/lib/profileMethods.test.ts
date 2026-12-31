import { describe, expect, it } from 'vitest';
import type { FlameNode } from './types';
import { callerLines, callerTree, frameOrigin, packageShares, profileValue, splitMethod } from './profileMethods';

describe('splitMethod', () => {
  it.each([
    ['com/ornek/Hesap.topla', 'com.ornek', 'Hesap.topla'],
    ['com.ornek.Hesap.topla', 'com.ornek', 'Hesap.topla'],
    ['net/http.(*conn).serve', 'net/http', '(*conn).serve'],
    ['github.com/ornek/pkg.Run', 'github.com/ornek/pkg', 'Run'],
    ['runtime.mallocgc', 'runtime', 'mallocgc'],
    ['memcpy', '', 'memcpy'],
  ])('%s', (name, pkg, method) => expect(splitMethod(name)).toEqual({ pkg, method }));
});

it('paket payı kendi süresinden, büyükten küçüğe', () => {
  expect(packageShares([{ name: 'java/util/concurrent/A.x', self: 1 }, { name: 'com/ornek/b/B.y', self: 5 }, { name: 'java/util/C.z', self: 2 }]))
    .toEqual([{ pkg: 'com.ornek', self: 5 }, { pkg: 'java.util', self: 3 }]);
});

it('birim: süre, bayt, sayı', () => {
  expect(profileValue(1_500_000_000, 'nanoseconds', 'en')).toMatch(/1\.5\d* ?s/);
  expect(profileValue(2048, 'bytes', 'en')).toMatch(/2(\.0+)? ?Ki?B/);
  expect(profileValue(1234, 'count', 'en')).toBe('1,234');
});

describe('callerTree', () => {
  const root: FlameNode = { name: 'root', value: 100, children: [
    { name: 'main', value: 100, children: [
      { name: 'a', value: 70, children: [{ name: 'x', value: 70, self: 70 }] },
      { name: 'b', value: 30, children: [{ name: 'x', value: 30, self: 10, children: [{ name: 'x', value: 20, self: 20 }] }] },
    ] },
  ] };
  it('en ağır çağıran önce, özyineleme iki kez sayılmaz', () => {
    const t = callerTree(root, 'x');
    expect(t.value).toBe(100);
    expect(t.children.map(c => [c.name, c.value])).toEqual([['a', 70], ['x', 20], ['b', 10]]);
    expect(callerLines(t).slice(0, 3).map(l => [l.name, l.depth])).toEqual([['a', 0], ['main', 1], ['x', 0]]);
    expect(callerLines(t, 40, 1).map(l => l.name)).toEqual(['a', 'x', 'b']);
  });
  it('kendi süresi olmayan metot toplamıyla', () => expect(callerTree(root, 'a').value).toBe(70));
  it('giriş noktasının çağıranı yok', () => expect(callerLines(callerTree(root, 'main'))).toEqual([]));
});

describe('frameOrigin', () => {
  it.each([
    ['com/ornek/siparis/SiparisServisi.kaydet', 'app'],
    ['com.ornek.siparis.SiparisServisi.kaydet', 'app'],
    ['Ornek.Siparis.SiparisServisi.Kaydet', 'app'],
    ['main.work', 'app'],
    ['org/springframework/web/servlet/FrameworkServlet.service', 'library'],
    ['org.apache.tomcat.util.net.NioEndpoint.run', 'library'],
    ['Newtonsoft.Json.JsonConvert.SerializeObject', 'library'],
    ['golang.org/x/net/http2.(*Framer).ReadFrame', 'library'],
    ['java/lang/Thread.run', 'runtime'],
    ['System.Threading.Thread.Sleep', 'runtime'],
    ['net/http.(*conn).serve', 'runtime'],
    ['runtime.mallocgc', 'runtime'],
    ['memcpy', 'runtime'],
    ['root', 'runtime'],
  ])('%s → %s', (name, want) => expect(frameOrigin(name)).toBe(want));
});
