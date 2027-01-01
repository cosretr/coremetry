package chstore

import "testing"

func TestPickOracleSessionSplit(t *testing.T) {
	usage := oracleSessionSplit{active: 318, inactive: 197}
	legacy := oracleSessionSplit{active: 320, inactive: 195}
	for _, tc := range []struct {
		name string
		in   map[string]oracleSessionSplit
		want oracleSessionSplit
	}{
		{"iki ad aynı sayıyı bildiriyor: toplanmaz", map[string]oracleSessionSplit{
			"oracledb.sessions.usage": usage, "oracledb.sessions": legacy}, usage},
		{"yalnız eski ad", map[string]oracleSessionSplit{"oracledb_sessions_value": legacy}, legacy},
		{"ilk ad sıfır: sıradaki", map[string]oracleSessionSplit{
			"oracledb.sessions.usage": {}, "oracledb.sessions": legacy}, legacy},
		{"hiç yok", nil, oracleSessionSplit{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := pickOracleSessionSplit(tc.in); got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
