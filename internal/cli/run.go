package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/corcelink/corcelink-cli/internal/api"
	"github.com/corcelink/corcelink-cli/internal/spec"
)

// flagDef : une option d'une commande générée.
type flagDef struct {
	opt    *spec.Option // paramètre de la requête ou en-tête
	field  *spec.Field  // champ du corps
	parent *spec.Field  // champ objet, pour une option pointée (--private-network.id)
}

func flagsOf(c *spec.Command) map[string]flagDef {
	m := map[string]flagDef{}
	for i := range c.Options {
		m[c.Options[i].Flag] = flagDef{opt: &c.Options[i]}
	}
	if c.Body != nil {
		for i := range c.Body.Fields {
			f := &c.Body.Fields[i]
			m[f.Flag] = flagDef{field: f}
			for j := range f.Sub {
				m[f.Sub[j].Flag] = flagDef{field: &f.Sub[j], parent: f}
			}
		}
	}
	return m
}

func (d flagDef) typ() string {
	if d.opt != nil {
		return d.opt.Type
	}
	return d.field.Type
}

// request : la requête construite depuis la ligne.
type request struct {
	path    string
	query   url.Values
	header  http.Header
	body    []byte
	args    map[string]string
	dryRun  bool
	argList []string
	obj     *object // corps, écrit en JSON au moment d'envoyer
	send    bool
}

// build lit les arguments et les options d'une commande et prépare la requête.
func (a *app) build(c *spec.Command, toks []token) (*request, error) {
	defs := flagsOf(c)
	r := &request{query: url.Values{}, header: http.Header{}, args: map[string]string{}}
	var positional []string
	body := &object{vals: map[string]any{}}
	if a.gDataSet {
		if c.Body == nil {
			return nil, usageError{a.t("unknown_option", "data")}
		}
		b, err := a.readData(a.gData)
		if err != nil {
			return nil, err
		}
		v, err := parseJSON(b)
		o, ok := v.(*object)
		if err != nil || !ok {
			msg := "objet attendu"
			if err != nil {
				msg = err.Error()
			}
			return nil, usageError{a.t("bad_data", msg)}
		}
		body = o
	}
	if a.gFileSet && c.Response.Kind != "binary" {
		return nil, usageError{a.t("unknown_option", "file")}
	}
	setBody := func(name string, v any) {
		if _, ok := body.vals[name]; !ok {
			body.keys = append(body.keys, name)
		}
		body.vals[name] = v
	}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.flag == "" {
			positional = append(positional, t.word)
			continue
		}
		d, ok := defs[t.flag]
		if !ok {
			msg := a.t("unknown_option", t.flag)
			var names []string
			for n := range defs {
				names = append(names, n)
			}
			if best := closest(t.flag, names); best != "" {
				msg += "\n" + a.t("did_you_mean", "--"+best)
			}
			return nil, usageError{msg}
		}
		val := t.value
		if !t.hasValue {
			if d.typ() == "boolean" {
				val = "true"
			} else {
				if i+1 >= len(toks) || (toks[i+1].flag != "" && toks[i+1].raw != "-") {
					return nil, usageError{a.t("missing_value", t.flag)}
				}
				i++
				val = toks[i].raw
			}
		}
		if d.opt != nil {
			v, err := a.scalar(t.flag, d.opt.Type, val, false)
			if err != nil {
				return nil, err
			}
			s := fmt.Sprint(v)
			if d.opt.In == "header" {
				r.header.Set(d.opt.Name, s)
			} else {
				r.query.Set(d.opt.Name, s)
				if d.opt.Name == "dry_run" && s == "true" {
					r.dryRun = true
				}
			}
			continue
		}
		f := d.field
		if d.parent != nil {
			v, err := a.scalar(t.flag, f.Type, val, false)
			if err != nil {
				return nil, err
			}
			cur, _ := body.vals[d.parent.Name].(*object)
			if cur == nil {
				cur = &object{vals: map[string]any{}}
				setBody(d.parent.Name, cur)
			}
			if _, ok := cur.vals[f.Name]; !ok {
				cur.keys = append(cur.keys, f.Name)
			}
			cur.vals[f.Name] = v
			continue
		}
		switch f.Type {
		case "strings", "string-or-strings":
			var list []any
			if prev, ok := body.vals[f.Name].([]any); ok && f.Type == "strings" {
				list = prev
			} else if prev, ok := body.vals[f.Name].(string); ok && f.Type == "string-or-strings" {
				list = []any{prev}
			}
			for _, p := range strings.Split(val, ",") {
				if p = strings.TrimSpace(p); p != "" {
					list = append(list, p)
				}
			}
			if f.Type == "string-or-strings" && len(list) == 1 {
				setBody(f.Name, list[0])
			} else {
				if list == nil {
					list = []any{}
				}
				setBody(f.Name, list)
			}
		case "map":
			m, _ := body.vals[f.Name].(*object)
			if m == nil {
				m = &object{vals: map[string]any{}}
			}
			for _, p := range splitPairs(val) {
				k, v, ok := strings.Cut(p, "=")
				if !ok || strings.TrimSpace(k) == "" {
					return nil, usageError{a.t("bad_map", t.flag, p)}
				}
				k = strings.TrimSpace(k)
				if _, ok := m.vals[k]; !ok {
					m.keys = append(m.keys, k)
				}
				m.vals[k] = v
			}
			setBody(f.Name, m)
		case "json":
			b, err := a.readData(val)
			if err != nil {
				return nil, err
			}
			v, err := parseJSON(b)
			if err != nil {
				return nil, usageError{a.t("bad_json", t.flag, err.Error())}
			}
			setBody(f.Name, v)
		default:
			v, err := a.scalar(t.flag, f.Type, val, f.Nullable)
			if err != nil {
				return nil, err
			}
			setBody(f.Name, v)
		}
	}
	// Arguments du chemin, dans l'ordre
	if len(positional) < len(c.Args) {
		var miss []string
		for _, arg := range c.Args[len(positional):] {
			miss = append(miss, "<"+arg.Name+">")
		}
		return nil, usageError{a.t("missing_args", strings.Join(miss, " "))}
	}
	if len(positional) > len(c.Args) {
		return nil, usageError{a.t("too_many_args", strings.Join(positional[len(c.Args):], " "))}
	}
	path := c.Path
	for i, arg := range c.Args {
		r.args[arg.Name] = positional[i]
		path = strings.Replace(path, "{"+arg.Name+"}", url.PathEscape(positional[i]), 1)
	}
	r.argList = positional
	r.path = path
	r.obj = body
	r.send = c.Body != nil && (len(body.keys) > 0 || c.Body.Required)
	return r, nil
}

// splitPairs : « a=1,b=2 » donne deux paires ; une virgule dans une valeur reste (« a=1,2 »).
func splitPairs(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if !strings.Contains(p, "=") && len(out) > 0 {
			out[len(out)-1] += "," + p
			continue
		}
		out = append(out, p)
	}
	return out
}

func (a *app) scalar(flag, typ, val string, nullable bool) (any, error) {
	if nullable && val == "null" {
		return nil, nil
	}
	switch typ {
	case "boolean":
		switch strings.ToLower(val) {
		case "true", "1", "oui", "yes":
			return true, nil
		case "false", "0", "non", "no":
			return false, nil
		}
		return nil, usageError{a.t("bad_bool", flag, val)}
	case "integer":
		if _, err := strconv.ParseInt(val, 10, 64); err != nil {
			return nil, usageError{a.t("bad_int", flag, val)}
		}
		return json.Number(val), nil
	case "number":
		if _, err := strconv.ParseFloat(val, 64); err != nil {
			return nil, usageError{a.t("bad_number", flag, val)}
		}
		return json.Number(val), nil
	}
	return val, nil
}

// readData : un texte JSON, @fichier ou - (entrée standard).
func (a *app) readData(v string) ([]byte, error) {
	switch {
	case v == "-":
		return io.ReadAll(a.Stdin)
	case strings.HasPrefix(v, "@"):
		return os.ReadFile(v[1:])
	}
	return []byte(v), nil
}

// ---- Exécution

func (a *app) execute(c *spec.Command, toks []token) error {
	r, err := a.build(c, toks)
	if err != nil {
		return err
	}
	if a.gWait && c.Wait == nil {
		return usageError{a.t("no_wait")}
	}
	if a.gAll && !c.Response.Paged {
		return usageError{a.t("no_all")}
	}
	if c.Response.Kind == "binary" && !a.gFileSet && a.StdoutTTY {
		return usageError{a.t("file_tty")}
	}
	key, err := a.apiKey()
	if err != nil {
		return err
	}
	if c.Destructive && !r.dryRun {
		if !a.gYes {
			if err := a.confirm(c, r); err != nil {
				return err
			}
		}
		// La confirmation donnée ici (question ou --yes) vaut le champ confirm de l'API (suppression d'une instance,
		// réinstallation, restauration d'un snapshot) : une seule confirmation, jamais implicite.
		if c.Body != nil {
			for _, f := range c.Body.Fields {
				if f.Name == "confirm" && f.Type == "boolean" {
					if _, set := r.obj.vals["confirm"]; !set {
						r.obj.keys = append(r.obj.keys, "confirm")
						r.obj.vals["confirm"] = true
						r.send = true
					}
				}
			}
		}
	}
	if r.send {
		b, err := json.Marshal(r.obj)
		if err != nil {
			return err
		}
		r.body = b
	}
	cl := a.client(key)
	res, err := cl.Do(a.ctx(), api.Request{Method: c.Method, Path: r.path, Query: r.query, Header: r.header, Body: r.body})
	if err != nil {
		return a.apiError(c, err)
	}
	switch {
	case c.Response.Kind == "binary" && res.Status < 300:
		return a.writeBinary(res.Body)
	case len(res.Body) == 0:
		if a.output == "table" {
			fmt.Fprintln(a.Stdout, a.t("done"))
		}
		return nil
	}
	if a.gAll {
		return a.allPages(cl, c, r, res.Body)
	}
	if a.gWait && !r.dryRun {
		return a.wait(cl, c, r, res.Body)
	}
	return a.print(c, res.Body, true)
}

func (a *app) confirm(c *spec.Command, r *request) error {
	what := strings.Join(c.Words, " ")
	if !a.StdinTTY {
		fmt.Fprintln(a.Stderr, a.t("need_yes", what))
		return exitErr{exitUsage}
	}
	fmt.Fprint(a.Stderr, a.t("confirm", a.summary(c), strings.Join(r.argList, " ")))
	line, _ := bufio.NewReader(a.Stdin).ReadString('\n')
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans != a.t("confirm_word") && ans != "oui" && ans != "yes" {
		fmt.Fprintln(a.Stderr, a.t("cancelled"))
		return exitErr{exitError}
	}
	return nil
}

// apiError écrit une erreur de l'API : code, explication, champs en cause (avec leur option), requête.
func (a *app) apiError(c *spec.Command, err error) error {
	var e *api.Error
	if !errors.As(err, &e) {
		fmt.Fprintln(a.Stderr, a.t("net_error", a.endpoint(), err))
		return exitErr{exitError}
	}
	msg := e.Detail
	if msg == "" {
		msg = e.Title
	}
	colon := " : "
	if a.lang == "en" {
		colon = ": "
	}
	fmt.Fprintf(a.Stderr, "%s%s%d %s%s%s\n", a.t("api_error"), colon, e.Status, e.Code, colon, msg)
	flags := map[string]string{}
	if c != nil {
		for _, o := range c.Options {
			flags[o.Name] = o.Flag
		}
		if c.Body != nil {
			for _, f := range c.Body.Fields {
				flags[f.Name] = f.Flag
				for _, s := range f.Sub {
					flags[f.Name+"."+s.Name] = s.Flag
				}
			}
		}
	}
	for _, f := range e.Errors {
		line := "  - " + f.Field
		if fl, ok := flags[f.Field]; ok {
			line += " (--" + fl + ")"
		}
		line += colon + f.Code
		if f.Message != "" {
			line += ", " + f.Message
		}
		fmt.Fprintln(a.Stderr, line)
	}
	var tail []string
	if e.RequestID != "" {
		tail = append(tail, a.t("request_id", e.RequestID))
	}
	if e.Type != "" && strings.HasPrefix(e.Type, "http") {
		tail = append(tail, a.t("see", e.Type))
	}
	if len(tail) > 0 {
		sep := " ; "
		if a.lang == "en" {
			sep = "; "
		}
		fmt.Fprintln(a.Stderr, "  "+strings.Join(tail, sep))
	}
	if e.Status == http.StatusNotFound {
		return exitErr{exitNotFound}
	}
	return exitErr{exitError}
}

func (a *app) writeBinary(b []byte) error {
	if !a.gFileSet {
		_, err := a.Stdout.Write(b)
		return err
	}
	if err := os.WriteFile(a.gFile, b, 0o644); err != nil {
		return err
	}
	fmt.Fprintln(a.Stderr, a.t("written", a.gFile, len(b)))
	return nil
}

// allPages suit next_cursor jusqu'à la dernière page et rend une seule liste.
func (a *app) allPages(cl *api.Client, c *spec.Command, r *request, first []byte) error {
	var items []json.RawMessage
	page := first
	q := url.Values{}
	for k, v := range r.query {
		q[k] = v
	}
	if q.Get("limit") == "" {
		q.Set("limit", "100")
	}
	for n := 0; ; n++ {
		var p struct {
			Data       []json.RawMessage `json:"data"`
			HasMore    bool              `json:"has_more"`
			NextCursor *string           `json:"next_cursor"`
		}
		if err := json.Unmarshal(page, &p); err != nil {
			return err
		}
		items = append(items, p.Data...)
		if !p.HasMore || p.NextCursor == nil || *p.NextCursor == "" || *p.NextCursor == q.Get("cursor") || n >= 1000 {
			break
		}
		q.Set("cursor", *p.NextCursor)
		res, err := cl.Do(a.ctx(), api.Request{Method: c.Method, Path: r.path, Query: q, Header: r.header})
		if err != nil {
			return a.apiError(c, err)
		}
		page = res.Body
	}
	if items == nil {
		items = []json.RawMessage{}
	}
	b, _ := json.Marshal(map[string]any{"data": items, "has_more": false, "next_cursor": nil})
	return a.print(c, b, false)
}

// ---- --wait

func transitional(status string) bool {
	return status == "pending" || (strings.HasSuffix(status, "ing") && status != "running")
}

func (a *app) progress(status string, start time.Time) {
	if a.StderrTTY {
		fmt.Fprintf(a.Stderr, "\r%s   ", a.t("waiting", status, time.Since(start).Round(time.Second)))
	}
}

func (a *app) endProgress() {
	if a.StderrTTY {
		fmt.Fprint(a.Stderr, "\r\033[K")
	}
}

func unwrap(v any) *object {
	o, _ := v.(*object)
	if d, ok := o.get("data"); ok {
		if inner, ok := d.(*object); ok {
			return inner
		}
	}
	return o
}

func (a *app) wait(cl *api.Client, c *spec.Command, r *request, first []byte) error {
	v, err := parseJSON(first)
	if err != nil {
		return a.print(c, first, true)
	}
	obj := unwrap(v)
	start := time.Now()
	deadline := start.Add(a.gTimeout)
	var path string
	switch c.Wait.Kind {
	case "operation":
		path = "/operations/" + url.PathEscape(obj.str("id"))
	default:
		path = c.Wait.Get
		for name, val := range r.args {
			path = strings.Replace(path, "{"+name+"}", url.PathEscape(val), 1)
		}
		if c.Wait.FromID != "" {
			if i := strings.Index(path, "{"); i >= 0 {
				j := strings.Index(path[i:], "}")
				path = path[:i] + url.PathEscape(obj.str(c.Wait.FromID)) + path[i+j+1:]
			}
		}
	}
	last := first
	status := obj.str("status")
	for {
		done, failed := a.settled(c.Wait, obj)
		if done {
			a.endProgress()
			if failed != "" {
				if c.Wait.Kind == "operation" {
					fmt.Fprintln(a.Stderr, a.t("op_failed", obj.str("id"), failed))
				}
				_ = a.print(c, last, true)
				return exitErr{exitError}
			}
			if c.Wait.Kind == "gone" {
				if a.output == "table" {
					fmt.Fprintln(a.Stdout, a.t("deleted"))
				}
				return nil
			}
			// Opération finie, -o id : l'identifiant de la ressource (pn-…), pas celui de l'opération.
			if c.Wait.Kind == "operation" && a.output == "id" {
				if res, ok := obj.get("resource"); ok {
					if ro, ok := res.(*object); ok && ro.str("id") != "" {
						fmt.Fprintln(a.Stdout, ro.str("id"))
						return nil
					}
				}
			}
			return a.print(c, last, true)
		}
		if time.Now().After(deadline) {
			a.endProgress()
			fmt.Fprintln(a.Stderr, a.t("wait_timeout", status, a.gTimeout))
			_ = a.print(c, last, true)
			return exitErr{exitTimeout}
		}
		a.progress(status, start)
		a.Sleep(a.Poll)
		res, err := cl.Do(a.ctx(), api.Request{Method: http.MethodGet, Path: path})
		if err != nil {
			var e *api.Error
			if c.Wait.Kind == "gone" && errors.As(err, &e) && e.Status == http.StatusNotFound {
				a.endProgress()
				if a.output == "table" {
					fmt.Fprintln(a.Stdout, a.t("deleted"))
				}
				return nil
			}
			a.endProgress()
			return a.apiError(nil, err)
		}
		last = res.Body
		v, err := parseJSON(res.Body)
		if err != nil {
			return err
		}
		obj = unwrap(v)
		status = obj.str("status")
	}
}

// settled dit si l'attente est finie, et pourquoi elle échoue le cas échéant.
func (a *app) settled(w *spec.Wait, obj *object) (bool, string) {
	status := obj.str("status")
	switch w.Kind {
	case "operation":
		switch status {
		case "succeeded":
			return true, ""
		case "failed":
			msg := "failed"
			if e, ok := obj.get("error"); ok {
				if eo, ok := e.(*object); ok {
					msg = eo.str("code")
					if d := eo.str("detail"); d != "" {
						msg += " : " + d
					}
				}
			}
			return true, msg
		}
		return false, ""
	case "gone":
		return status == "deleted", ""
	}
	if status == "error" {
		return true, "error"
	}
	if transitional(status) {
		return false, ""
	}
	if op, ok := obj.get("operation"); ok && op != nil {
		return false, ""
	}
	if busy, ok := obj.get("busy"); ok && busy == true {
		return false, ""
	}
	if len(w.Target) > 0 {
		for _, t := range w.Target {
			if status == t {
				return true, ""
			}
		}
		return false, ""
	}
	return true, ""
}
