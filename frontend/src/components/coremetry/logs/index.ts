// components/coremetry/logs — v0.10.1821 (Log Search Faz 1). /logs bileşikleri;
// servis Logs sekmesinin ileride bağlayacağı kompakt kip de buradan gelir.
export { LogQueryInput } from './LogQueryInput';
export type { LogQueryInputProps } from './LogQueryInput';
export { LogQueryErrorLine } from './LogQueryErrorLine';
export type { LogQueryErrorLineProps } from './LogQueryErrorLine';
export { DisplayOptions } from './DisplayOptions';
export type { DisplayOptionsProps } from './DisplayOptions';
export { LoadStatus } from './LoadStatus';
export { FieldSidebar, fieldsPanelOpen, useFieldsPanel } from './FieldSidebar';
export { LogDetailSheet } from './LogDetailSheet';
export { LogFieldSearch } from './LogFieldSearch';
export { LogContextSection, CONTEXT_RUNGS } from './LogContextSection';
export { StackBlock, ExceptionBadge, LogExceptionSection } from './StackBlock';
export { TraceChip, traceChipView, fmtTraceDuration } from './TraceChip';
export type { TraceChipProps } from './TraceChip';
export type { StackBlockProps } from './StackBlock';
export type { LogContextSectionProps } from './LogContextSection';
export type { LogDetailSheetProps } from './LogDetailSheet';
export type { FieldSidebarProps, FieldStatsScope } from './FieldSidebar';
export type { LoadStatusProps, LoadStatusItem } from './LoadStatus';
export { TraceLogsView } from './TraceLogsView'; // v0.10.1889 — birleşik trace + log görünümü (3.6)
export type { TraceLogsViewProps } from './TraceLogsView';
export { HistogramMarkers } from './HistogramMarkers';
export { PatternCompare, compareSummary } from './PatternCompare';
export type { PatternCompareProps } from './PatternCompare';
export type { HistogramMarkersProps } from './HistogramMarkers';
// v0.10.1900 — CompactLogSearch (servis Logs sekmesi, 3.10) bilerek BURADA DEĞİL:
// LogsHistogram üzerinden uPlot'u modül yüklenirken çeker; barrel'a girerse
// coremetry barrel'ını içe aktaran her dosya grafik motorunu yükler. Doğrudan
// yoldan içe aktar: '@/components/coremetry/logs/CompactLogSearch'.
