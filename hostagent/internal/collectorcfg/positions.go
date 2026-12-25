package collectorcfg

import (
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/platform"
)

// PositionsFile — the file under PositionsDir for a receiver (its component
// ID), named by the Collector's file_storage extension.
func PositionsFile(receiver string) string {
	return "receiver_" + strings.Replace(receiver, "/", "_", 1)
}

// StalePositions — the receivers of the config next whose saved position must
// not be used, given the config in use until now (nil = none). A position is
// good only when the last Collector on this server kept it. Otherwise that
// channel was read by a Collector that keeps none (collector.path, an older
// agent), or by nobody because it was switched off, or the folder came with
// the image this server was built from.
func StalePositions(prev, next []byte) []string {
	was, now := parsePositions(prev), parsePositions(next)
	same := platform.SameHost(was.host.ID, now.host.ID) && platform.SameHost(was.host.Machine, now.host.Machine)
	return slices.DeleteFunc(now.receivers, func(id string) bool { return same && slices.Contains(was.receivers, id) })
}

type positionsHost struct {
	ID      string `yaml:"host_id"`
	Machine string `yaml:"machine"`
}

type savedPositions struct {
	host      positionsHost
	receivers []string // that keep their position, sorted
}

// parsePositions — an unreadable config kept nothing.
func parsePositions(b []byte) (out savedPositions) {
	var doc struct {
		Extensions map[string]positionsHost `yaml:"extensions"`
		Receivers  map[string]struct {
			Storage string `yaml:"storage"`
		} `yaml:"receivers"`
	}
	if yaml.Unmarshal(b, &doc) != nil {
		return out
	}
	out.host = doc.Extensions[positionsID]
	for id, r := range doc.Receivers {
		if r.Storage == positionsID {
			out.receivers = append(out.receivers, id)
		}
	}
	slices.Sort(out.receivers)
	return out
}
