import { describe, expect, it } from 'vitest';
import { codeLocationFromAttrs, codeLocationLabel, codeLocationTitle, spanStack } from './codeOrigin';

describe('codeLocationFromAttrs', () => {
  const cases: [string, Record<string, string>, string | null, string?][] = [
    ['yeni ad, tam', { 'code.function.name': 'com.example.OrderService.place', 'code.file.path': '/src/OrderService.java', 'code.line.number': '130' }, 'OrderService.place() · OrderService.java:130', 'com.example.OrderService'],
    ['eski ad, tam', { 'code.namespace': 'com.example.OrderService', 'code.function': 'place', 'code.filepath': 'OrderService.java', 'code.lineno': '7' }, 'OrderService.place() · OrderService.java:7', 'com.example.OrderService'],
    ['yeni ad eskiyi ezer', { 'code.function.name': 'com.example.New.run', 'code.function': 'old', 'code.namespace': 'com.example.New' }, 'New.run()', 'com.example.New'],
    ['satır ve dosya yok (Java ajanı)', { 'code.namespace': 'com.example.A', 'code.function': 'b' }, 'A.b()', 'com.example.A'],
    ['satır var, dosya yok: satır yazılmaz', { 'code.function.name': 'com.example.A.b', 'code.lineno': '7' }, 'A.b()', 'com.example.A'],
    ['geçersiz satır', { 'code.file.path': 'A.java', 'code.lineno': '-1' }, 'A.java', ''],
    ['Windows yolu', { 'code.function.name': 'Example.Orders.Worker.Run', 'code.file.path': 'C:\\src\\Worker.cs', 'code.line.number': '12' }, 'Worker.Run() · Worker.cs:12', 'Example.Orders.Worker'],
    ['Java lambda', { 'code.function.name': 'com.example.Main$$Lambda/0x0000748ae4149c00.go' }, 'Main.go()', 'com.example.Main'],
    ['Go', { 'code.function.name': 'github.com/my/repo/pkg.Foo' }, 'pkg.Foo()', 'github.com/my/repo/pkg'],
    ['PHP', { 'code.function.name': 'GuzzleHttp\\Client::transfer' }, 'Client.transfer()', 'GuzzleHttp\\Client'],
    ['yalnız işlev', { 'code.function': 'fopen' }, 'fopen()', ''],
    ['yalnız sınıf', { 'code.namespace': 'com.example.A' }, 'A', 'com.example.A'],
    ['yalnız satır', { 'code.lineno': '5' }, null],
    ['mainframe, eski ad', { 'code.namespace': 'com.ibm.ctg.client.JavaGateway', 'code.function': 'flow' }, null],
    ['mainframe, yeni ad', { 'code.function.name': 'com.ibm.ctg.client.JavaGateway.flow' }, null],
    ['benzer önek mainframe değil', { 'code.namespace': 'com.example.ctgish.Client', 'code.function': 'x' }, 'Client.x()', 'com.example.ctgish.Client'],
    ['çerçeve sınıfı servisin kodu değil', { 'code.namespace': 'org.springframework.boot.autoconfigure.web.servlet.error.BasicErrorController', 'code.function': 'error' }, null],
    ['kuyruk sürücüsü servisin kodu değil', { 'code.namespace': 'com.ibm.mq.MQQueue', 'code.function': 'put' }, null],
    ['kitaplık, yalnız sınıf', { 'code.namespace': 'com.ibm.mq.MQQueue' }, null],
    ['işlev adı ad alanıyla başlıyor', { 'code.namespace': 'orders', 'code.function': 'orders_list' }, 'orders.orders_list()', 'orders'],
    ['eski işlev adı zaten tam', { 'code.namespace': 'com.example.A', 'code.function': 'com.example.A.b' }, 'A.b()', 'com.example.A'],
    ['tam yeni ada eski ad alanı eklenmez', { 'code.function.name': 'com.example.New.run', 'code.namespace': 'com.other.Old' }, 'New.run()', 'com.example.New'],
    ['ayraçsız yeni ada ad alanı eklenir', { 'code.function.name': 'run', 'code.namespace': 'com.example.Old' }, 'Old.run()', 'com.example.Old'],
    ['Spring vekili', { 'code.namespace': 'com.example.A$$SpringCGLIB$$0', 'code.function': 'b' }, 'A.b()', 'com.example.A$$SpringCGLIB$$0'],
    ['öznitelik yok', { 'http.route': '/x' }, null],
  ];
  it.each(cases)('%s', (_n, attrs, label, cls) => {
    const l = codeLocationFromAttrs(attrs);
    expect(l && codeLocationLabel(l)).toBe(label);
    if (l) expect(l.class).toBe(cls);
  });
  it('null öznitelik', () => expect(codeLocationFromAttrs(null)).toBeNull());
});

describe('derleyicinin ürettiği adlar', () => {
  it.each([
    ['.NET lambda', 'Example.W.<>c__DisplayClass5_0', '<Run>b__0', 'W.Run()'],
    ['.NET async lambda', 'Example.W.<>c.<<RunAsync>b__0_0>d', 'MoveNext', 'W.RunAsync()'],
    ['.NET kurucu', 'Example.W.', 'ctor', 'new W()'],
    ['.NET genel tür', 'Example.Repo`1', 'Get', 'Repo.Get()'],
    ['Java kurucu', 'com.example.A', '<init>', 'new A()'],
    ['Java lambda', 'com.example.A', 'lambda$run$0', 'A.run()'],
    ['Java iç sınıf olduğu gibi', 'com.example.A$Inner', 'run', 'A$Inner.run()'],
  ])('%s', (_n, cls, method, label) => {
    const l = { class: cls, method, file: '', line: 0 };
    expect(codeLocationLabel(l)).toBe(label);
    expect(codeLocationTitle(l)).toBe(`${cls}.${method}`);
  });
});

describe('spanStack', () => {
  const ev = (s: string) => ({ name: 'exception', timeNano: 1, attributes: { 'exception.stacktrace': s } });
  it('son exception, yoksa öznitelik, yoksa boş', () => {
    expect(spanStack({ events: [ev('a'), ev('b'), ev('')], attributes: {} })).toBe('b');
    expect(spanStack({ events: [], attributes: { 'exception.stacktrace': 'c' } })).toBe('c');
    expect(spanStack({ events: [], attributes: {} })).toBe('');
  });
});
