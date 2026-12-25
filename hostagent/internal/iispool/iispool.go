// Package iispool reads IIS application pools from applicationHost.config
// and adds or takes back per-pool environment variables in its text. It is
// pure: bytes in, bytes out. Nothing else in the file moves, so taking back
// restores a pool byte for byte (docs/agent/windows-agent-design.md K4).
package iispool

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
)

// Pool is one application pool as configured.
type Pool struct {
	Name    string
	Runtime string // managedRuntimeVersion: "v4.0", "v2.0", "" = No Managed Code
	X86     bool   // enable32BitAppOnWin64
	Sites   []string
	Env     map[string]string // the pool's own variables
	// KeepOnChange — recycling.disallowRotationOnConfigChange.
	KeepOnChange bool
	// KeepRefused — the pool itself says false there: its owner wants a
	// restart on every configuration change.
	KeepRefused bool
	Apps        []App
}

// App is one application served by the pool.
type App struct{ Site, Path, Dir string } // Dir as written, may hold %VAR%

// Key is the pool name as IIS compares it: case does not matter. Two names
// have the same key exactly when strings.EqualFold says so.
func Key(name string) string {
	return strings.Map(func(r rune) rune {
		low := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			low = min(low, f)
		}
		return low
	}, name)
}

// Var is one environment variable.
type Var struct{ Name, Value string }

// Pools lists the pools in file order. defaultsEnv says that
// applicationPoolDefaults carries variables of its own: a pool that gets its
// own list may no longer see those.
func Pools(src []byte) (pools []Pool, defaultsEnv bool, err error) {
	els, err := scan(src)
	if err != nil {
		return nil, false, err
	}
	def := Pool{Runtime: "v2.0"} // of the IIS schema; IIS 8 and later write v4.0 into the pool defaults
	for _, e := range els {
		switch e.path {
		case defaultsPath:
			e.applyTo(&def)
		case defaultsPath + "/recycling":
			def.KeepOnChange = e.flag("disallowRotationOnConfigChange", def.KeepOnChange)
		case defaultsPath + "/environmentVariables/add":
			defaultsEnv = true
		}
	}
	index := map[string]int{}
	for _, e := range els {
		if e.path == poolPath {
			p := def
			p.Name, p.Env = e.attr["name"], map[string]string{}
			e.applyTo(&p)
			index[Key(p.Name)] = len(pools)
			pools = append(pools, p)
		}
	}
	at := func(name string) *Pool {
		if i, ok := index[Key(name)]; ok {
			return &pools[i]
		}
		return nil
	}
	siteDefault := "DefaultAppPool"
	for _, e := range els {
		if e.path == sitesPath+"/applicationDefaults" && e.attr["applicationPool"] != "" {
			siteDefault = e.attr["applicationPool"]
		}
	}
	perSite := map[string]string{}
	for _, e := range els {
		if e.path == sitesPath+"/site/applicationDefaults" && e.attr["applicationPool"] != "" {
			perSite[e.site] = e.attr["applicationPool"]
		}
	}
	var app *App // the application the elements below belong to
	for _, e := range els {
		switch e.path {
		case poolPath + "/environmentVariables/add":
			if p := at(e.pool); p != nil {
				p.Env[e.attr["name"]] = e.attr["value"]
			}
		case poolPath + "/recycling":
			if p := at(e.pool); p != nil {
				p.KeepOnChange = e.flag("disallowRotationOnConfigChange", p.KeepOnChange)
				p.KeepRefused = e.attr["disallowRotationOnConfigChange"] != "" && !e.flag("disallowRotationOnConfigChange", false)
			}
		case sitesPath + "/site/application":
			name := e.attr["applicationPool"]
			if name == "" {
				name = perSite[e.site]
			}
			if name == "" {
				name = siteDefault
			}
			app = nil
			if p := at(name); p != nil {
				if !slices.Contains(p.Sites, e.site) {
					p.Sites = append(p.Sites, e.site)
				}
				p.Apps = append(p.Apps, App{Site: e.site, Path: e.attr["path"]})
				app = &p.Apps[len(p.Apps)-1]
			}
		case sitesPath + "/site/application/virtualDirectory":
			if app != nil && e.attr["path"] == "/" {
				app.Dir = e.attr["physicalPath"]
			}
		}
	}
	return pools, defaultsEnv, nil
}

// Change is what Add did to one pool: its element before and after.
type Change struct {
	Pool   string `json:"pool"`
	Before string `json:"before"`
	After  string `json:"after"`
	Vars   []Var  `json:"vars"`
	// Keep — the change also set disallowRotationOnConfigChange.
	Keep bool `json:"keep"`
}

var (
	// ErrNoPool — the pool is not in the file (deleted or renamed).
	ErrNoPool = errors.New("no such application pool")
	// ErrTaken — a variable is already set there, by somebody else.
	ErrTaken = errors.New("already set on the pool")
)

// Add writes vars into the pool, and with keep also tells IIS not to recycle
// the pool when its configuration changes. A variable that is already there
// is never replaced (ErrTaken). Without vars only the recycle setting is
// written.
func Add(src []byte, pool string, vars []Var, keep bool) ([]byte, Change, error) {
	els, err := scan(src)
	if err != nil {
		return nil, Change{}, err
	}
	p, ok := find(els, poolPath, pool)
	if !ok {
		return nil, Change{}, fmt.Errorf("%q: %w", pool, ErrNoPool)
	}
	for _, e := range els {
		if e.path != poolPath+"/environmentVariables/add" || !strings.EqualFold(e.pool, pool) {
			continue
		}
		for _, v := range vars {
			if strings.EqualFold(e.attr["name"], v.Name) {
				return nil, Change{}, fmt.Errorf("%s: %w", v.Name, ErrTaken)
			}
		}
	}
	nl, in := layout(src, p.start)
	var add strings.Builder
	for _, v := range vars {
		fmt.Fprintf(&add, "%s%s<add name=\"%s\" value=\"%s\" />", nl, in+"        ", esc(v.Name), esc(v.Value))
	}
	var eds []edit
	var kids strings.Builder // new children of the pool element
	if env, ok := find(els, poolPath+"/environmentVariables", pool); len(vars) == 0 {
	} else if !ok {
		fmt.Fprintf(&kids, "%s    <environmentVariables>%s%s    </environmentVariables>", nl+in, add.String(), nl+in)
	} else if env.selfClosed {
		eds = append(eds, edit{lead(src, env.openEnd-2), env.openEnd, ">" + add.String() + nl + in + "    </environmentVariables>"})
	} else {
		at := env.openEnd // behind the last entry: a <clear /> in the list drops what stands before it
		for _, e := range els {
			if e.start >= env.openEnd && e.end <= env.end {
				at = max(at, e.end)
			}
		}
		eds = append(eds, edit{at, at, add.String()})
	}
	c := Change{Pool: p.attr["name"], Vars: vars}
	if keep {
		rec, ok := find(els, poolPath+"/recycling", pool)
		switch {
		case ok && rec.flag("disallowRotationOnConfigChange", false):
		case ok && rec.attr["disallowRotationOnConfigChange"] != "":
			return nil, Change{}, fmt.Errorf("disallowRotationOnConfigChange: %w", ErrTaken)
		case ok:
			at := rec.start + len("<recycling")
			eds = append(eds, edit{at, at, keepAttr})
			c.Keep = true
		default:
			fmt.Fprintf(&kids, "%s    <recycling%s />", nl+in, keepAttr)
			c.Keep = true
		}
	}
	if kids.Len() > 0 {
		if p.selfClosed {
			eds = append(eds, edit{lead(src, p.openEnd-2), p.openEnd, ">" + kids.String() + nl + in + "</add>"})
		} else {
			eds = append(eds, edit{p.openEnd, p.openEnd, kids.String()})
		}
	}
	out := apply(src, eds)
	els, err = scan(out)
	if err != nil {
		return nil, Change{}, fmt.Errorf("the changed file does not parse: %w", err)
	}
	q, ok := find(els, poolPath, pool)
	if !ok {
		return nil, Change{}, fmt.Errorf("%q: %w after the change", pool, ErrNoPool)
	}
	c.Before, c.After = string(src[p.start:p.end]), string(out[q.start:q.end])
	return out, c, nil
}

// Remove takes a change back. An untouched pool gets its old bytes; one that
// somebody edited since only loses what is still ours: a variable with
// another value stays. A pool that is gone needs nothing (ErrNoPool).
func Remove(src []byte, c Change) ([]byte, error) {
	els, err := scan(src)
	if err != nil {
		return nil, err
	}
	p, ok := find(els, poolPath, c.Pool)
	if !ok {
		return nil, fmt.Errorf("%q: %w", c.Pool, ErrNoPool)
	}
	if string(src[p.start:p.end]) == c.After {
		return apply(src, []edit{{p.start, p.end, c.Before}}), nil
	}
	ours := map[string]string{}
	for _, v := range c.Vars {
		ours[Key(v.Name)] = v.Value
	}
	var eds []edit
	left := 0
	for _, e := range els {
		if !strings.HasPrefix(e.path, poolPath+"/environmentVariables/") || !strings.EqualFold(e.pool, c.Pool) {
			continue
		}
		if v, ok := ours[Key(e.attr["name"])]; ok && v == e.attr["value"] && strings.HasSuffix(e.path, "/add") {
			eds = append(eds, edit{lead(src, e.start), e.end, ""})
		} else {
			left++
		}
	}
	hadEnv := strings.Contains(c.Before, "<environmentVariables")
	if env, ok := find(els, poolPath+"/environmentVariables", c.Pool); ok && left == 0 && !hadEnv && len(eds) > 0 {
		eds = []edit{{lead(src, env.start), env.end, ""}}
	}
	out := apply(src, append(eds, unguard(src, els, c)...))
	if _, err := scan(out); err != nil {
		return nil, fmt.Errorf("the changed file does not parse: %w", err)
	}
	return out, nil
}

// unguard — the edits that take our disallowRotationOnConfigChange out.
func unguard(src []byte, els []element, c Change) []edit {
	rec, ok := find(els, poolPath+"/recycling", c.Pool)
	if !ok || !c.Keep {
		return nil
	}
	if len(rec.attr) == 1 && rec.selfClosed && !strings.Contains(c.Before, "<recycling") &&
		rec.flag("disallowRotationOnConfigChange", false) {
		return []edit{{lead(src, rec.start), rec.end, ""}}
	}
	if i := bytes.Index(src[rec.start:rec.openEnd], []byte(keepAttr)); i >= 0 {
		return []edit{{rec.start + i, rec.start + i + len(keepAttr), ""}}
	}
	return nil
}

// Release takes only the recycle setting of a change back; the variables
// stay where they are. The returned change is what is left to take back.
func Release(src []byte, c Change) ([]byte, Change, error) {
	els, err := scan(src)
	if err != nil {
		return nil, Change{}, err
	}
	if _, ok := find(els, poolPath, c.Pool); !ok {
		return nil, Change{}, fmt.Errorf("%q: %w", c.Pool, ErrNoPool)
	}
	was := Element(src, c.Pool)
	out := apply(src, unguard(src, els, c))
	if _, err := scan(out); err != nil {
		return nil, Change{}, fmt.Errorf("the changed file does not parse: %w", err)
	}
	c.Keep = false
	if was == c.After { // else somebody edited the pool: its old bytes are no longer the way back
		c.After = Element(out, c.Pool)
	}
	return out, c, nil
}

// Guard is the opposite of Release: it puts the recycle setting into a pool
// that carries the rest of the change, and the returned change is all of it.
// A pool that has the setting stays as it is; one that says false there is
// ErrTaken.
func Guard(src []byte, c Change) ([]byte, Change, error) {
	was := Element(src, c.Pool)
	out, g, err := Add(src, c.Pool, nil, true)
	if err != nil {
		return nil, Change{}, err
	}
	if !g.Keep {
		return src, c, nil
	}
	if c.Keep = true; was == c.After {
		c.After = g.After
	} else { // edited by somebody: not to be taken for untouched
		c.After = ""
	}
	return out, c, nil
}

// Element is the pool's text in the file, "" when it is not there.
func Element(src []byte, pool string) string {
	els, err := scan(src)
	if err != nil {
		return ""
	}
	p, ok := find(els, poolPath, pool)
	if !ok {
		return ""
	}
	return string(src[p.start:p.end])
}

const (
	poolPath     = "configuration/system.applicationHost/applicationPools/add"
	defaultsPath = "configuration/system.applicationHost/applicationPools/applicationPoolDefaults"
	sitesPath    = "configuration/system.applicationHost/sites"
	keepAttr     = ` disallowRotationOnConfigChange="true"`
)

// element is one XML element with its place in the text.
type element struct {
	path, pool, site string // pool / site: the enclosing one
	attr             map[string]string
	start, openEnd   int // the start tag
	end              int // after the end tag
	selfClosed       bool
}

func (e element) flag(name string, def bool) bool {
	switch strings.ToLower(e.attr[name]) {
	case "true":
		return true
	case "false":
		return false
	}
	return def
}

func (e element) applyTo(p *Pool) {
	if v, ok := e.attr["managedRuntimeVersion"]; ok {
		p.Runtime = v
	}
	p.X86 = e.flag("enable32BitAppOnWin64", p.X86)
}

var bom = []byte("\xef\xbb\xbf")

// scan lists every element. Only UTF-8 is accepted, what IIS itself writes.
func scan(src []byte) ([]element, error) {
	base := 0
	if bytes.HasPrefix(src, bom) {
		base = len(bom)
	}
	d := xml.NewDecoder(bytes.NewReader(src[base:]))
	var els []element
	var open []int
	for {
		at := int(d.InputOffset()) + base
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		now := int(d.InputOffset()) + base
		switch t := t.(type) {
		case xml.StartElement:
			e := element{path: t.Name.Local, attr: map[string]string{}, start: at, openEnd: now,
				selfClosed: src[now-2] == '/'}
			if len(open) > 0 {
				up := els[open[len(open)-1]]
				e.path, e.pool, e.site = up.path+"/"+e.path, up.pool, up.site
			}
			for _, a := range t.Attr {
				e.attr[a.Name.Local] = a.Value
			}
			switch e.path {
			case poolPath:
				e.pool = e.attr["name"]
			case sitesPath + "/site":
				e.site = e.attr["name"]
			}
			open = append(open, len(els))
			els = append(els, e)
		case xml.EndElement:
			els[open[len(open)-1]].end = now
			open = open[:len(open)-1]
		}
	}
	if len(els) == 0 || els[0].path != "configuration" {
		return nil, errors.New("not an IIS configuration file")
	}
	return els, nil
}

// find — pool names are not case sensitive in IIS.
func find(els []element, path, pool string) (element, bool) {
	for _, e := range els {
		if e.path == path && strings.EqualFold(e.pool, pool) {
			return e, true
		}
	}
	return element{}, false
}

type edit struct {
	from, to int
	text     string
}

// apply makes the edits, which do not overlap.
func apply(src []byte, eds []edit) []byte {
	out := append([]byte{}, src...)
	for len(eds) > 0 { // from the back, so offsets stay valid
		last := 0
		for i := range eds {
			if eds[i].from > eds[last].from {
				last = i
			}
		}
		e := eds[last]
		out = append(out[:e.from], append([]byte(e.text), out[e.to:]...)...)
		eds = append(append([]edit{}, eds[:last]...), eds[last+1:]...)
	}
	return out
}

// layout — the file's line end and the indent of the element at start.
func layout(src []byte, start int) (nl, indent string) {
	nl = "\n"
	if bytes.Contains(src, []byte("\r\n")) {
		nl = "\r\n"
	}
	line := src[bytes.LastIndexByte(src[:start], '\n')+1 : start]
	if len(bytes.TrimLeft(line, " \t")) == 0 {
		indent = string(line)
	}
	return nl, indent
}

// lead — start of the white space in front of an element.
func lead(src []byte, start int) int {
	return len(bytes.TrimRight(src[:start], " \t\r\n"))
}

func esc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
