// Sunucu 200 dönse de bölümlerinden biri okunamamış olabilir: `failed` bölüm
// adlarını, `changesFailed` deploy / rollout okumasını taşır. SAF.
import type { AnnotationsResponse } from './types';

export const annotationsFailed = (a: AnnotationsResponse | undefined): boolean => !!a?.failed?.length || !!a?.changesFailed;
