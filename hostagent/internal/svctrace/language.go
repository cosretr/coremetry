package svctrace

import (
	"slices"
	"strings"
	"time"
)

// Kind names the language a service is traced in. It stands in the state
// file: never change one.
type Kind string

// KindJava is the empty one: the records from when there was only Java have
// none, and an agent from then still reads those of today.
const KindJava Kind = ""

// language is everything that depends on what runs in the service. Choosing,
// writing, taking back, the safety net and the books belong to the engine and
// are the same for all. An implementation has no state and touches nothing.
type language interface {
	kind() Kind
	title() string // for messages
	words() words

	// reads — does a variable of the whole server, in capitals, matter?
	reads(name string) bool
	// mark is in the variables of every service that has ours, whatever the
	// version: how they are found without a record.
	mark(w world) string

	// change puts our part and vars into what the service has. All that is
	// there stays, in its place.
	change(w world, before Value, vars []Var) (Change, error)
	// removable — those of c.Vars that are only ours: another tool may have
	// come to need the same variable with the same value.
	removable(entries []string, c Change) []Var
	// strip takes our part out of an entry that is not one of c.Vars; false =
	// nothing of it is left.
	strip(entry string, c Change) (string, bool)
	// mask is the entry without the place our part has in it, see alike.
	mask(entry string, c Change) string
	// holds — is the part without which nothing is traced still there?
	holds(entries []string, c Change) bool
	// replaced — has another tool put its own in the place of that part?
	replaced(w world, entries []string) bool
	// adopt makes a change out of what is ours without a record: the state
	// file got lost, or the service was copied. nil = nothing of ours.
	adopt(w world, entries []string) *Change

	// processes of the service in this language, seen with what c wrote; c may
	// be nil.
	processes(s Service, c *Change) []running
	version(s Service) string // for the list, with the name; "" = no process
	// knows — is there a process of the language, also one that cannot be
	// traced?
	knows(s Service) bool
	// runs — has a process of now started with ours, of whatever version?
	runs(w world, s Service) bool

	// foreign names another tracing tool that the service has or will have,
	// "" = none.
	foreign(w world, s Service) string
	// refuses — why a running service that never had our variables cannot be
	// traced. entries are its own variables.
	refuses(w world, s Service, entries []string) Reason
	// clashes — what the files of the running application have against ours
	// (why), or why they could not be looked at (unseen).
	clashes(w world, s Service) (why, unseen Reason)
	// notes — what there is to know about a service that can be traced.
	notes(w world, s Service) []string
	// fits — can every process of the service live with the change?
	fits(w world, s Service, c Change) Reason
}

// running is one process of a service, in the eyes of its language.
type running struct {
	started time.Time
	ours    bool // it started with the part of the change that traces
	loaded  bool // the agent is in it
}

// words are the reasons that name the language.
type words struct {
	down    Reason // the service started, no process of it stays
	awaited Reason // the service started, its process is still to come
	lost    Reason // the process does not have our variables
}

// languages — the first is the one of a service that shows none.
var languages = []language{java{}, framework{}}

// languageOf returns nil for a kind that a newer agent has written.
func languageOf(k Kind) language {
	for _, l := range languages {
		if l.kind() == k {
			return l
		}
	}
	return nil
}

// language — of the record when there is one, else what runs in the service.
// nil: see languageOf.
func (r *record) language(s Service) language {
	for _, c := range []*Change{r.Change, r.Next} {
		if c != nil {
			return languageOf(c.Kind)
		}
	}
	if ls := runningIn(s); len(ls) > 0 {
		return ls[0]
	}
	for _, l := range languages {
		if l.knows(s) {
			return l
		}
	}
	return languages[0]
}

// runningIn — the languages with a process that can be traced.
func runningIn(s Service) (out []language) {
	for _, l := range languages {
		if len(l.processes(s, nil)) > 0 {
			out = append(out, l)
		}
	}
	return out
}

// ofServer — does this variable of the whole server matter here?
func ofServer(name string) bool {
	up := strings.ToUpper(name)
	return strings.HasPrefix(up, "OTEL_") || slices.ContainsFunc(languages, func(l language) bool { return l.reads(up) })
}
