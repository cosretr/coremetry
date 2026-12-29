// useSadeShell — yeni kabuk (sade tema dilim 2) açık mı: kurulum bayrağı ya da bu tarayıcıdaki
// deneme (lib/theme.ts sadeOn). Kapalıyken üst çubuk, menü ve Services bugünkü DOM'u çizer.
import { useSyncExternalStore } from 'react';
import { sadeOn, subscribeSade } from './theme';

export const useSadeShell = (): boolean => useSyncExternalStore(subscribeSade, sadeOn, () => false);
