import { describe, it, expect } from 'vitest';
import { renderToString } from 'react-dom/server';
import { CopyButton } from './CopyButton';

describe('CopyButton — erişilebilir ad', () => {
  it('title verildiyse aria-label odur; verilmediyse Copy', () => {
    expect(renderToString(<CopyButton value="x" title="Adı kopyala" />)).toContain('aria-label="Adı kopyala"');
    expect(renderToString(<CopyButton value="x" />)).toContain('aria-label="Copy"');
  });
});
