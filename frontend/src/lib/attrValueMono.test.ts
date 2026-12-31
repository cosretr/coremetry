import { describe, expect, it } from 'vitest';
import { attrValueMono } from './spanAttrGroups';

// Operatör onayı 2026-12-31: span özniteliklerinde mono yalnız kimlik ve sorguda.
describe('attrValueMono', () => {
  it.each([
    ['k8s.pod.uid', '1682eb76-dcdc-4673-ad4c-729be3596689', true],
    ['container.id', '3f2a9c1b7d5e4f60812a3b4c5d6e7f80', true],
    ['oci.manifest.digest', 'sha256:3f2a9c1b7d5e4f60812a3b4c5d6e7f80', true],
    ['db.query.text', 'SELECT 1', true],
    ['url.full', 'http://odeme.example.com/TerminalService.asmx', false],
    ['k8s.pod.name', 'terminal-service-8b478d6b9-r9898', false],
    ['http.request.body.size', '12345678901234567', false],
    ['error.type', 'java.net.SocketTimeoutException', false],
    ['http.request.method', 'POST', false],
  ])('%s = %s → %s', (k, v, want) => expect(attrValueMono(k, v)).toBe(want));
});
