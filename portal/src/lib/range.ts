export const WINDOWS = ['15m', '1h', '3h', '12h'] as const;
export type WindowId = (typeof WINDOWS)[number];
export const isWindow = (v: unknown): v is WindowId => WINDOWS.includes(v as WindowId);

export type DateRangeFilter = {
  days?: number;
  window?: WindowId;
  from?: string;
  to?: string;
};

export const dateRangeQuery = (r: DateRangeFilter | number): string => {
  if (typeof r === 'number') return `days=${r}`;
  if (r.window) return `window=${r.window}`;
  if (r.from && r.to) return `from=${r.from}&to=${r.to}`;
  return `days=${r.days ?? 7}`;
};
