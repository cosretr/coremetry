package api

// chat_named_subject_prefetch.go — öznesi ADIYLA yazılmış soruların ön okuması:
// veritabanı kullanıcıları, özgül hata kodu, servis logları, grafik. chat_subject_prefetch.go'nun parçası; modelin
// seçemediği ya da takım sormaya kaçtığı okumayı sunucu döngüden önce koşar.

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

// namedSubjectCall — eşleşen ilk okuma (ok=false → koşmaz).
func (s *Server) namedSubjectCall(ctx context.Context, in subjectPrefetchIn) (string, json.RawMessage, bool) {
	if in.Blocked || in.Offered == nil || strings.TrimSpace(in.Question) == "" || pastedErrorAsk(in.Question) {
		return "", nil, false
	}
	tool, v, ok := s.dbUsersCall(ctx, in)
	if !ok {
		if a, hit := pathCallArgs(in, s.guidedServiceNames(ctx)); hit { // "A'dan B'ye hangi yoldan" (chat_answers.go)
			tool, v, ok = mcptools.LFDependenciesName, a, true
		}
	}
	if !ok {
		if a, hit := s.errorCodeCall(ctx, in); hit {
			tool, v, ok = mcptools.LFTopErrorsName, a, true
		} else if a, hit := s.logPatternsCall(ctx, in); hit {
			tool, v, ok = mcptools.LFTopErrorsName, a, true
		}
	}
	if !ok {
		if a, hit := chartAskArgs(in.Question, s.guidedServiceNames(ctx), namedRange(in, subjectPrefetchDefault)); hit {
			a.Env = in.Env
			tool, v, ok = mcptools.LFMetricChartName, a, true
		}
	}
	if !ok || !in.Offered(tool) {
		return "", nil, false
	}
	args, _ := json.Marshal(v)
	return tool, args, true
}

// namedRange — SAF: yazılmış pencere; yazılmadıysa def.
func namedRange(in subjectPrefetchIn, def int) int {
	if _, explicit := guidedRangeSExplicit(normalizeGuidedMsg(in.Question)); explicit || in.WindowStated {
		_, r := in.scope()
		return int(r)
	}
	return def
}

func (s *Server) dbUsersCall(ctx context.Context, in subjectPrefetchIn) (string, any, bool) {
	user, ok := dbUserAsk(in.Question)
	if !ok {
		return "", nil, false
	}
	a := mcptools.LFTopErrorsArgs{Breakdown: dbUsersView, DBUser: user, RangeS: namedRange(in, dbUsersSeedRangeS)}
	from, to := mcptools.LoopFirstWindow(ctx, a.RangeS)
	if rows, err := s.dbTargetRows(ctx, from, to); err == nil {
		a.Database = dbHealthTextTarget(in.Question, rows)
	}
	if a.Database == "" && in.Page != nil {
		a.Database = in.Page.Database
	}
	if a.Database == a.DBUser {
		a.DBUser = ""
	}
	if in.Service != "" && dbNameInText(in.Question, in.Service) {
		a.Service = in.Service
	}
	return mcptools.LFTopErrorsName, a, a.Database != "" || a.DBUser != ""
}
