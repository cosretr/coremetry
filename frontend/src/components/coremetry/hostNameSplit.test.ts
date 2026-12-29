import { describe, it, expect } from 'vitest';
import { splitHostDomain } from './hostNameSplit';

describe('splitHostDomain', () => {
  it('makine adını alan adından ayırır', () => {
    expect(splitHostDomain('node-worker-014.dc1.ornek.local')).toEqual(['node-worker-014', '.dc1.ornek.local']);
  });
  it('IP, noktasız ad ve boş metin bölünmez', () => {
    for (const s of ['10.0.0.5', '10.0.0.5:9100', 'node-01', '', '.local', 'node.']) expect(splitHostDomain(s)).toEqual([s, '']);
  });
});
