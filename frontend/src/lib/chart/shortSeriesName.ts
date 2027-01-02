/** Kısa görünen ad: ortak baş kısım ("/api/v1") atılır ("GET /api/v1/x" → "GET /x"). */
export const shortSeriesName = (name: string, prefix = ''): string => (prefix ? name.replace(`${prefix}/`, '/') : name);
