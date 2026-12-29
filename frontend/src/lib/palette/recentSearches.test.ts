// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import { getRecentSearches, recentSearchRows, recordRecentSearch, RECENT_SEARCH_CAP } from './recentSearches';

beforeEach(() => localStorage.clear());

describe('son aramalar', () => {
  it('en yeni başta, büyük/küçük harf tekrarı tek kayıt, en çok beş', () => {
    ['ab', 'cd', 'ef', 'gh', 'ij', 'kl', 'CD'].forEach(recordRecentSearch);
    expect(getRecentSearches()).toEqual(['CD', 'kl', 'ij', 'gh', 'ef']);
    expect(getRecentSearches()).toHaveLength(RECENT_SEARCH_CAP);
  });
  it('tek harf ve boşluk yazılmaz; bozuk kayıt boş liste', () => {
    recordRecentSearch(' a '); recordRecentSearch('   ');
    expect(getRecentSearches()).toEqual([]);
    localStorage.setItem('coremetry.recentSearches', '{"x":1}');
    expect(getRecentSearches()).toEqual([]);
  });
  it('satırlar yalnız boş kutuda', () => {
    expect(recentSearchRows(['ab'], '')[0]).toMatchObject({ group: 'history', label: 'ab', searchText: 'ab' });
    expect(recentSearchRows(['ab'], 'x')).toEqual([]);
  });
});
