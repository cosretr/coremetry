package chstore

// problem_ongoing.go — "açık Problem" tek tanım: çözülmemiş her Problem.
// Üstlenilmiş (acknowledged) Problem sürer; `Status: "open"` onu düşürür ve
// "açık Problem yok" yanlış olur. Problems listesi ve rozeti de böyle sayar.

// Ongoing — SAF: süzgeci çözülmemiş Problem'lere daraltır.
func (f ProblemFilter) Ongoing() ProblemFilter {
	f.Status, f.NotStatuses = "", []string{"resolved"}
	return f
}
