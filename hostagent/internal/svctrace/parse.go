package svctrace

import (
	"encoding/xml"
	"strings"
	"time"
)

// parseEvent reads one entry of the System log.
func parseEvent(s string) (Event, error) {
	var x struct {
		System struct {
			EventID     int
			TimeCreated struct {
				SystemTime time.Time `xml:"SystemTime,attr"`
			}
		}
		EventData struct {
			Data []string
		}
	}
	if err := xml.Unmarshal([]byte(s), &x); err != nil {
		return Event{}, err
	}
	e := Event{ID: x.System.EventID, Time: x.System.TimeCreated.SystemTime}
	for _, d := range x.EventData.Data {
		e.Texts = append(e.Texts, strings.TrimSpace(d))
	}
	return e, nil
}
