/** "makine.alan.adi" → ["makine", ".alan.adi"]. IP adresi ve noktasız ad bölünmez. */
export function splitHostDomain(name: string): [string, string] {
  const i = name.indexOf('.');
  if (i <= 0 || i === name.length - 1 || !/[a-z]/i.test(name.slice(0, i))) return [name, ''];
  return [name.slice(0, i), name.slice(i)];
}
