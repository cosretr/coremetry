-- 0018_server_logs_rollback.sql — server_logs geri alma. TABLODAKİ LOGLAR SİLİNİR.
-- Önce Settings'ten sunucu logları anahtarını kapat (ingest podları en geç
-- 30 sn'de `logs` tablosuna döner), sonra koş. Sıra: sarmalayıcı → parça.
DROP TABLE IF EXISTS server_logs ON CLUSTER uptrace_all SYNC;
DROP TABLE IF EXISTS server_logs_local ON CLUSTER uptrace_all SYNC;
