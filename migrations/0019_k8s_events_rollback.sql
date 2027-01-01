-- 0019_k8s_events_rollback.sql — k8s_events geri alma. TABLODAKİ OLAYLAR SİLİNİR.
-- Önce Settings'ten Kubernetes olayları anahtarını kapat (okuma en geç
-- 30 sn'de durur), sonra koş. Sıra: sarmalayıcı → parça.
DROP TABLE IF EXISTS k8s_events ON CLUSTER uptrace_all SYNC;
DROP TABLE IF EXISTS k8s_events_local ON CLUSTER uptrace_all SYNC;
