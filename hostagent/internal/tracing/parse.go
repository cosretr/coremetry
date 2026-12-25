package tracing

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

// Pure readers for what Windows hands out as text; the Windows adapter only
// fetches it.

// sharedConfig — does redirection.config send IIS to a shared folder?
func sharedConfig(b []byte) (bool, error) {
	var c struct {
		XMLName  xml.Name `xml:"configuration"`
		Redirect struct {
			Enabled string `xml:"enabled,attr"`
		} `xml:"configurationRedirection"`
	}
	if err := xml.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &c); err != nil {
		return false, fmt.Errorf("redirection.config: %w", err)
	}
	switch strings.ToLower(strings.TrimSpace(c.Redirect.Enabled)) {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	}
	return false, fmt.Errorf("redirection.config: enabled=%q", c.Redirect.Enabled)
}

// poolOf reads the pool name from the command line of a w3wp.exe:
// … -ap "Payments Api" -v "v4.0" …
func poolOf(commandLine string) (string, bool) {
	const flag = ` -ap "`
	i := strings.Index(commandLine, flag)
	if i < 0 {
		return "", false
	}
	name, _, ok := strings.Cut(commandLine[i+len(flag):], `"`)
	return name, ok && name != ""
}

// poolStates reads "appcmd list apppool /xml".
func poolStates(b []byte) (map[string]PoolState, error) {
	var out struct {
		Pools []struct {
			Name  string `xml:"APPPOOL.NAME,attr"`
			State string `xml:"state,attr"`
		} `xml:"APPPOOL"`
	}
	if err := xml.Unmarshal([]byte(text(b)), &out); err != nil {
		return nil, fmt.Errorf("appcmd list apppool: %w", err)
	}
	m := map[string]PoolState{}
	for _, p := range out.Pools {
		m[iispool.Key(p.Name)] = PoolState(p.State)
	}
	return m, nil
}

// text — UTF-16LE with or without its mark, else as it is.
func text(b []byte) string {
	wide := bytes.HasPrefix(b, []byte{0xff, 0xfe})
	if wide {
		b = b[2:]
	}
	if !wide && (len(b) < 2 || b[1] != 0) {
		return string(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

// eventQuery — an XPath for wevtutil.
func eventQuery(provider string, since time.Time, ids ...int) string {
	or := make([]string, len(ids))
	for i, id := range ids {
		or[i] = "EventID=" + strconv.Itoa(id)
	}
	return fmt.Sprintf("*[System[Provider[@Name='%s'] and (%s) and TimeCreated[@SystemTime>='%s']]]",
		provider, strings.Join(or, " or "), since.UTC().Format("2006-01-02T15:04:05.000Z"))
}

// parseEvents reads "wevtutil qe … /f:xml": one <Event> after the other,
// without a root. An entry that is no XML is left out: event texts come from
// anywhere.
func parseEvents(b []byte) ([]Event, error) {
	var out []Event
	bad := 0
	for _, part := range strings.SplitAfter(text(b), "</Event>") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		e, err := parseEvent(part)
		if err != nil {
			bad++
			continue
		}
		if e.ID != 0 {
			out = append(out, e)
		}
	}
	if bad > 0 && len(out) == 0 {
		return nil, errors.New("wevtutil: no entry could be read")
	}
	return out, nil
}

func parseEvent(s string) (Event, error) {
	var x struct {
		System struct {
			EventID     int
			TimeCreated struct {
				SystemTime time.Time `xml:"SystemTime,attr"`
			}
		}
		EventData struct {
			Data []struct {
				Name string `xml:"Name,attr"`
				Text string `xml:",chardata"`
			}
		}
	}
	if err := xml.Unmarshal([]byte(s), &x); err != nil {
		return Event{}, err
	}
	// By name, or by place where the entry has no names.
	data := func(name string, at int) string {
		for _, d := range x.EventData.Data {
			if strings.EqualFold(d.Name, name) {
				return strings.TrimSpace(d.Text)
			}
		}
		if at < len(x.EventData.Data) && x.EventData.Data[at].Name == "" {
			return strings.TrimSpace(x.EventData.Data[at].Text)
		}
		return ""
	}
	e := Event{ID: x.System.EventID, Time: x.System.TimeCreated.SystemTime}
	if e.ID == evAppError {
		if !strings.EqualFold(data("AppName", 0), "w3wp.exe") {
			return Event{}, nil
		}
		pid, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(data("ProcessId", 8)), "0x"), 16, 32)
		if err != nil {
			return Event{}, nil // without the process it says nothing here
		}
		e.PID, e.What = uint32(pid), data("ModuleName", 3)
		return e, nil
	}
	if e.ID == evUnread || e.ID == evNoRead {
		return e, nil // about the file, not about a pool
	}
	e.Pool = data("AppPoolID", 0)
	if e.ID != evDisabled {
		pid, _ := strconv.ParseUint(data("ProcessID", 1), 10, 32)
		e.PID = uint32(pid)
	}
	return e, nil
}
