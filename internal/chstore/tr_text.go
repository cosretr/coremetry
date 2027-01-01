package chstore

// tr_text.go — Problem standardının Türkçe sayı biçimleri, paket dışı okuyan
// için (Problem e-postası: notify/problem_mail.go). Tek tanım burada kalır;
// maildeki sayı ekrandaki ve sohbetteki sayıyla aynı yazılır.

// TRNum — SAF: "15,4" · "382" (ondalık virgül, sondaki sıfır atılır).
func TRNum(v float64) string { return trNum(v) }

// TRPct — SAF: "%15,4".
func TRPct(v float64) string { return trPct(v) }

// TRMs — SAF: "320 ms" · "1,45 sn".
func TRMs(v float64) string { return trMs(v) }

// TRCount — SAF: tam sayı, binlik noktalı ("2.480").
func TRCount(v float64) string { return groupInt(v, '.') }

// TRPossessive — SAF: TRNum çıktısının iyelik eki ("%15,4" + "'ü").
func TRPossessive(num string) string { return trPossessive(num) }
