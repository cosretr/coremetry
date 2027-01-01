// Ana listeler okunamayınca ham "HTTP 504: {…}" ya da yalnız "Sorgu başarısız"
// yazıyordu: kullanıcı ne yapacağını bilmiyordu.
import { describe, it, expect } from 'vitest';
import { readErrorKind, readErrorMessage, readErrorRaw } from './readError';
import { UnauthorizedError } from './api';

describe('readErrorKind', () => {
  it.each([
    ['HTTP 504: <html><body>504 Gateway Time-out</body></html>', 'timeout'],
    ['HTTP 500: {"error":"code: 159, message: Timeout exceeded: elapsed 30 s"}', 'timeout'],
    ['HTTP 500: {"error":"context deadline exceeded"}', 'timeout'],
    ['İstek 60 sn içinde yanıtlanmadı. Aralığı daralt ya da filtreleri azalt', 'timeout'],
    ['Request timed out after 60s', 'timeout'],
    ['HTTP 403: {"error":"forbidden"}', 'auth'],
    ['HTTP 401: unauthorized', 'auth'],
    ['Failed to fetch', 'network'],
    ['Load failed', 'network'],
    ['HTTP 502: Bad Gateway', 'network'],
    ['HTTP 503: Service Unavailable', 'network'],
    ['HTTP 502: {"error":"upstream metrics backend: response larger than 8 MiB"}', 'other'],
    ['HTTP 503: {"error":"metrics backend not configured"}', 'other'],
    ['HTTP 500: {"error":"dial tcp 10.0.0.1:9000: i/o timeout"}', 'other'],
    ['HTTP 500: {"error":"code: 241, memory limit"}', 'other'],
    ['', 'other'],
  ])('%j → %s', (text, want) => {
    expect(readErrorKind(new Error(text))).toBe(want);
    expect(readErrorKind(text)).toBe(want);
  });
  it('UnauthorizedError adından tanınır', () => {
    expect(readErrorKind(new UnauthorizedError('x'))).toBe('auth');
  });
});

it('cümle ve ham metin', () => {
  const e = new Error('HTTP 504: {"error":"query timed out"}');
  expect(readErrorMessage(e, 'tr')).toBe('Sorgu uzun sürdü. Aralığı kısaltıp tekrar deneyin.');
  expect(readErrorMessage(e, 'tr', true)).toBe('Sorgu uzun sürdü. Biraz sonra tekrar deneyin.');
  expect(readErrorRaw(e)).toBe('HTTP 504: query timed out');
  expect(readErrorRaw(new Error('HTTP 502: <html><h1>Bad Gateway</h1></html>'))).toBe('HTTP 502: Bad Gateway');
  expect(readErrorRaw(undefined)).toBe('');
});
