package chstore

// problem_engine_facts.go — pm: satırının yapılı alanları. Yeni kolon yok:
// açıklama düz cümleler ve son satırda tek bir "Veri: {json}" taşır. Ekran,
// mail ve sayım cümleyi değil bu alanları okur (Problem.Facts).

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// EngineFacts — bir Problemin ekranda ayrı duran bilgileri. Birim "%" ise
// değerler yüzde, "ms" ise milisaniye, "kayıt" ise bekleyen kayıttır; birim
// boşsa sayı yoktur.
type EngineFacts struct {
	Unit        string  `json:"unit,omitempty"`
	Now         float64 `json:"now,omitempty"`         // son 5 dakika
	Peak        float64 `json:"peak,omitempty"`        // en kötü dakika
	Normal      float64 `json:"normal,omitempty"`      // arızadan önceki olağan değer
	NormalKnown bool    `json:"normalKnown,omitempty"` // false: olağan değer bilinmiyor

	FailedPeak  float64 `json:"failedPeak,omitempty"`  // en kötü dakikada başarısız istek
	FailedTotal float64 `json:"failedTotal,omitempty"` // arıza boyunca başarısız istek

	Affected         []string `json:"affected,omitempty"`         // ilk birkaç ad
	AffectedCount    int      `json:"affectedCount,omitempty"`    // kök dışında hepsi
	AffectedServices int      `json:"affectedServices,omitempty"` // bunların kaçı servis

	Root     string `json:"root,omitempty"`     // sorunun çıktığı yer
	RootSure bool   `json:"rootSure,omitempty"` // false: kesin değil
	Reason   string `json:"reason,omitempty"`   // neden orası
	Cause    string `json:"cause,omitempty"`    // ölçülen neden; boş = henüz belli değil

	LoadTimes float64 `json:"loadTimes,omitempty"` // aynı anda istek sayısı kaç katına çıktı
	EndNs     int64   `json:"endNs,omitempty"`     // son bozuk dakikanın sonu (kapanış anı değil)

	Entity string `json:"entity,omitempty"` // kökün kimliği; ekranda gösterilmez
	Closed string `json:"closed,omitempty"` // kapanış nedeni
}

const (
	engineFactsMark = "Veri: "
	engineNoCause   = "Nedeni henüz belli değil."
)

// factNum — Türkçe sayı: 41.000 · 15,4 · 0,3.
func factNum(v float64) string {
	if math.Abs(v) >= 100 {
		v = math.Round(v)
	}
	s := strings.Replace(strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64), ".", ",", 1)
	for i := len(s) - 3; i > 0 && !strings.Contains(s, ","); i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

func factMs(v float64) string {
	if v >= 1000 {
		return factNum(v/1000) + " sn"
	}
	return factNum(math.Round(v)) + " ms"
}

// Sentences — SAF: alanların düz cümleleri; boş alan cümle üretmez.
func (f EngineFacts) Sentences() []string {
	var out []string
	add := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }
	switch {
	case f.Unit == "%" && f.NormalKnown:
		add("Normali %%%s, en yüksek %%%s.", factNum(f.Normal), factNum(f.Peak))
	case f.Unit == "%":
		add("En yüksek %%%s. Normal değeri bilinmiyor.", factNum(f.Peak))
	case f.Unit == "ms" && f.NormalKnown:
		add("Yanıt %s yerine %s.", factMs(f.Normal), factMs(f.Peak))
	case f.Unit == "ms":
		add("Yanıt %s.", factMs(f.Peak))
	case f.Unit == "kayıt":
		add("Kuyrukta %s kayıt bekliyor.", factNum(f.Now))
	}
	if f.FailedPeak >= 1 {
		add("En kötü dakikada %s istek başarısız oldu.", factNum(f.FailedPeak))
	}
	if f.LoadTimes >= 2 {
		add("Aynı anda istek sayısı yaklaşık %s katına çıktı.", factNum(math.Round(f.LoadTimes)))
	}
	if f.Root != "" {
		if f.RootSure {
			add("Sorunun çıktığı yer: %s.", f.Root)
		} else {
			add("Sorunun çıktığı yer büyük olasılıkla %s.", f.Root)
		}
	}
	if f.Cause != "" {
		add("Nedeni: %s.", f.Cause)
	} else {
		add("%s", engineNoCause)
	}
	if n := len(f.Affected); n > 0 {
		s := "Etkilenen: " + strings.Join(f.Affected, ", ")
		if more := f.AffectedCount - n; more > 0 {
			s += fmt.Sprintf(" ve %d tane daha", more)
		}
		out = append(out, s)
	}
	return out
}

func (f EngineFacts) line() string {
	b, err := json.Marshal(f)
	if err != nil { // sonsuz ya da NaN sayı: sayısız yaz, kimlik kaybolmasın
		b, _ = json.Marshal(EngineFacts{Entity: f.Entity, Root: f.Root, RootSure: f.RootSure, Cause: f.Cause, Closed: f.Closed})
	}
	return engineFactsMark + string(b)
}

// EngineDescription — SAF: pm: satırının açıklaması.
func EngineDescription(title, prio, why string, f EngineFacts) string {
	lines := append([]string{title}, f.Sentences()...)
	return strings.Join(append(lines, EnginePriorityLine(prio, why), f.line()), "\n")
}

// EngineCloseDescription — SAF: kapanan satırın açıklaması. past: cümleyi geçmiş
// zamana çevirir.
func EngineCloseDescription(desc string, past func(string) string, reason string) string {
	f, ok := ParseEngineFacts(desc)
	lines := engineHumanLines(desc)
	if len(lines) > 0 && past != nil {
		lines[0] = past(lines[0])
	}
	lines = append(lines, EngineClosedLine(reason))
	if ok {
		f.Closed = reason
		lines = append(lines, f.line())
	}
	return strings.Join(lines, "\n")
}

// ParseEngineFacts — SAF: açıklamadaki yapılı alanlar. Eski biçimli satırda
// (v1.0.51 ve öncesi) yalnız kimlik okunur; ok = alan satırı vardı.
func ParseEngineFacts(desc string) (f EngineFacts, ok bool) {
	for line := range strings.SplitSeq(desc, "\n") {
		if raw, found := strings.CutPrefix(line, engineFactsMark); found {
			if json.Unmarshal([]byte(raw), &f) == nil {
				return f, true
			}
		}
		if id, found := strings.CutPrefix(line, engineEntityMark); found {
			f.Entity = id
		}
	}
	return f, false
}

func engineHumanLines(desc string) []string {
	var out []string
	for line := range strings.SplitSeq(desc, "\n") {
		if !strings.HasPrefix(line, engineFactsMark) && !strings.HasPrefix(line, engineEntityMark) {
			out = append(out, line)
		}
	}
	return out
}

// EnginePlainDescription — SAF: kanala ve ekrana giden açıklama; kimlik ve alan
// satırı düşer. Motorun satırı değilse aynen.
func EnginePlainDescription(p Problem) string {
	if !IsEngineProblem(p.RuleID) {
		return p.Description
	}
	return strings.Join(engineHumanLines(p.Description), "\n")
}

// attachEngineFacts — SAF: okunan pm: satırına yapılı alanlar. Açıklama aynen
// kalır: satırı olduğu gibi geri yazan yollar var.
func attachEngineFacts(p *Problem) {
	if !IsEngineProblem(p.RuleID) {
		return
	}
	if f, ok := ParseEngineFacts(p.Description); ok {
		p.Facts = &f
	}
}
