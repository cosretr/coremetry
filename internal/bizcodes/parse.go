package bizcodes

// parse.go — v0.10.2514: toplu içe aktarma metni (yapıştırılan CSV / TSV).
//
// Satır biçimi: `tür,kod,ad[,not]`. Ayırıcı satır başına seçilir: sekme varsa
// TSV; yoksa virgül; satırda virgül yok ama noktalı virgül varsa `;`
// (Excel'in Türkçe CSV çıktısı). Alanlar CSV kurallarıyla tırnaklanabilir
// (adda virgül varsa "…"). Tür yazımları: channel / kanal, function /
// fonksiyon. İlk dolu satırın ilk alanı kind / tür / tur / type ise başlıktır
// ve atlanır. Boş satırlar ve `#` ile başlayanlar atlanır. Aynı (tür, kod)
// yapıştırmada ikinci kez gelirse sonraki satır hatalıdır.

import (
	"encoding/csv"
	"fmt"
	"strings"
)

// ParsedLine — bir girdi satırının sonucu (Line 1 tabanlı).
type ParsedLine struct {
	Line  int    `json:"line"`
	Kind  Kind   `json:"kind,omitempty"`
	Code  string `json:"code,omitempty"`
	Name  string `json:"name,omitempty"`
	Note  string `json:"note,omitempty"`
	Error string `json:"error,omitempty"`
	// HasNote — satırda 4. alan VAR mı (yoksa merge mevcut notu korur).
	HasNote bool `json:"-"`
}

// Entry — satırın kaydı.
func (p ParsedLine) Entry() Entry {
	return Entry{Kind: p.Kind, Code: p.Code, Name: p.Name, Note: p.Note}
}

// ImportCounts — planın sayıları.
type ImportCounts struct {
	Added     int `json:"added"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	Removed   int `json:"removed"`
	Total     int `json:"total"`
}

func splitFields(line string) ([]string, error) {
	if strings.Contains(line, "\t") {
		return strings.Split(line, "\t"), nil
	}
	r := csv.NewReader(strings.NewReader(line))
	r.Comma = ','
	if !strings.Contains(line, ",") && strings.Contains(line, ";") {
		r.Comma = ';'
	}
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	return r.Read()
}

func isHeader(first string) bool {
	switch strings.ToLower(strings.TrimSpace(first)) {
	case "kind", "tür", "tur", "type":
		return true
	}
	return false
}

// CountLines — SAF: içe aktarılacak (boş / yorum olmayan) satır sayısı.
func CountLines(text string) int {
	n := 0
	for _, l := range strings.Split(text, "\n") {
		t := strings.TrimSpace(l)
		if t != "" && !strings.HasPrefix(t, "#") {
			n++
		}
	}
	return n
}

// ParseImport — SAF: metin → satır sonuçları (yalnız boş olmayan satırlar).
func ParseImport(text string) []ParsedLine {
	text = strings.TrimPrefix(text, string(rune(0xFEFF))) // BOM
	var out []ParsedLine
	seen := map[string]int{}
	first := true
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, "\r")
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		p := ParsedLine{Line: i + 1}
		fields, err := splitFields(line)
		if err != nil {
			p.Error = "satır okunamadı: " + err.Error()
			out = append(out, p)
			first = false
			continue
		}
		for j := range fields {
			fields[j] = strings.TrimSpace(fields[j])
		}
		if first {
			first = false
			if len(fields) > 0 && isHeader(fields[0]) {
				continue
			}
		}
		switch {
		case len(fields) < 3:
			p.Error = "en az 3 alan gerekli: tür,kod,ad[,not]"
		case len(fields) > 4:
			p.Error = "en çok 4 alan: tür,kod,ad,not (adda virgül varsa tırnak içine alın)"
		}
		if p.Error != "" {
			out = append(out, p)
			continue
		}
		e := Entry{Kind: Kind(fields[0]), Code: fields[1], Name: fields[2]}
		if len(fields) == 4 {
			e.Note, p.HasNote = fields[3], true
		}
		ne, err := Normalize(e)
		p.Kind, p.Code, p.Name, p.Note = ne.Kind, ne.Code, ne.Name, ne.Note
		if err != nil {
			p.Error = strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")
			out = append(out, p)
			continue
		}
		k := indexKey(ne.Kind, ne.Code)
		if prev, dup := seen[k]; dup {
			p.Error = fmt.Sprintf("aynı tür ve kod %d. satırda da var", prev)
		} else {
			seen[k] = p.Line
		}
		out = append(out, p)
	}
	return out
}

// Invalid — SAF: hatalı satır sayısı.
func Invalid(lines []ParsedLine) int {
	n := 0
	for _, l := range lines {
		if l.Error != "" {
			n++
		}
	}
	return n
}

// PlanImport — SAF: geçerli satırları mevcut kayıtlara uygular. merge:
// eşleşen kayıt güncellenir (satırda not yoksa mevcut not kalır), yeniler
// eklenir, kalanlar dokunulmaz. replace: sonuç yalnız satırlardır; listede
// olmayan her mevcut kayıt silinir (Removed).
func PlanImport(cur []Entry, lines []ParsedLine, replace bool) ([]Entry, ImportCounts) {
	var c ImportCounts
	idx := make(map[string]int, len(cur))
	for i, e := range cur {
		idx[indexKey(e.Kind, e.Code)] = i
	}
	var next []Entry
	if !replace {
		next = append([]Entry(nil), cur...)
	}
	kept := map[string]bool{}
	for _, l := range lines {
		if l.Error != "" {
			continue
		}
		e := l.Entry()
		k := indexKey(e.Kind, e.Code)
		i, exists := idx[k]
		if exists && !l.HasNote {
			e.Note = cur[i].Note
		}
		switch {
		case !exists:
			c.Added++
		case cur[i] == e:
			c.Unchanged++
		default:
			c.Updated++
		}
		kept[k] = true
		if replace || !exists {
			next = append(next, e)
		} else {
			next[i] = e
		}
	}
	if replace {
		for _, e := range cur {
			if !kept[indexKey(e.Kind, e.Code)] {
				c.Removed++
			}
		}
	}
	return next, c
}
