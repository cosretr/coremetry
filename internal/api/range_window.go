package api

import (
	"net/http"
	"time"
)

// range_window.go — v0.10.2585 (operator-reported, Backtrace ile aynı sınıf):
// özel aralık seçiliyken bazı uçlara yalnız süre (`since`) gidiyordu; sunucu
// "şimdiden geriye" okuyordu (03:34–03:45 seçiliyken 10:20–10:31 gösterilir).
// İstemci özel aralıkta mutlak `from` / `to` (ns) da gönderir; bu yardımcılar
// onları okur. Yoksa ya da tutarsızsa eski davranış (since, bitiş = şimdi).

// absRangeWindow — SAF: ?from=&to= (ns) geçerli mi (ikisi de > 0, to > from).
func absRangeWindow(r *http.Request) (from, to time.Time, ok bool) {
	f, t := parseTime(r.URL.Query().Get("from")), parseTime(r.URL.Query().Get("to"))
	if f.IsZero() || t.IsZero() || !t.After(f) {
		return time.Time{}, time.Time{}, false
	}
	return f, t, true
}

// sinceWindow — since ve bitiş (sıfır = şimdi): mutlak pencere varsa onun
// boyu ve bitişi, yoksa ?since= (varsayılan def) ve sıfır bitiş.
func sinceWindow(r *http.Request, def time.Duration) (time.Duration, time.Time) {
	if f, t, ok := absRangeWindow(r); ok {
		return t.Sub(f), t
	}
	return parseDuration(r.URL.Query().Get("since"), def), time.Time{}
}

// spanOf — SAF: since + bitiş (sıfır = şimdi) → [from, to].
func spanOf(since time.Duration, end time.Time) (time.Time, time.Time) {
	if end.IsZero() {
		end = time.Now()
	}
	return end.Add(-since), end
}
